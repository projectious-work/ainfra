// Package editor shows doctor findings in an editor over the Language Server
// Protocol. It reads saved files only and changes nothing.
package editor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/projectious-work/ainfra/internal/diagnostic"
)

// Check returns the doctor findings of one contract directory. kind is
// "template" or "deployment".
type Check func(kind, directory string) ([]diagnostic.Diagnostic, error)

// Options composes the server.
type Options struct {
	Version string
	Check   Check
	// Problems receives failures of a check that has no findings.
	Problems io.Writer
}

type server struct {
	options     Options
	writer      io.Writer
	initialized bool
	shutdown    bool
	folders     []string
	// bounded stays true when the last workspace folder is removed.
	bounded bool
	// uris keeps the spelling that the editor uses for a file.
	uris map[string]string
	// findings holds the last check of each directory by file.
	findings map[string]map[string][]lspDiagnostic
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspDiagnostic struct {
	Range    lspRange `json:"range"`
	Severity int      `json:"severity"`
	Code     string   `json:"code"`
	Source   string   `json:"source"`
	Message  string   `json:"message"`
}

// Serve answers one editor until it sends exit, its input ends, or ctx ends.
// It reports whether the editor ended the session in the agreed way.
func Serve(ctx context.Context, reader io.Reader, writer io.Writer, options Options) (bool, error) {
	type input struct {
		body []byte
		err  error
	}
	session := &server{options: options, writer: writer, uris: map[string]string{},
		findings: map[string]map[string][]lspDiagnostic{}}
	inputs := make(chan input)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		buffered := bufio.NewReaderSize(reader, maximumHeader)
		for {
			body, err := readMessage(buffered)
			select {
			case inputs <- input{body: body, err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return false, nil
		case next := <-inputs:
			if errors.Is(next.err, io.EOF) {
				return false, nil
			}
			if next.err != nil {
				return false, next.err
			}
			ended, err := session.handle(next.body)
			if ended || err != nil {
				return session.shutdown && err == nil, err
			}
		}
	}
}

func (session *server) handle(body []byte) (ended bool, err error) {
	var received message
	if err := json.Unmarshal(body, &received); err != nil {
		null := json.RawMessage("null")
		return false, session.refuse(&null, codeParse, "the message is not valid JSON")
	}
	if received.ID != nil {
		if received.Method == "" {
			return false, nil // A response; the server sends no requests.
		}
		return false, session.request(received)
	}
	if received.Method == "exit" {
		return true, nil
	}
	if !session.initialized || session.shutdown {
		return false, nil
	}
	return false, session.notification(received)
}

func (session *server) request(received message) error {
	switch {
	case session.shutdown:
		return session.refuse(received.ID, codeInvalidRequest, "the server is shutting down")
	case received.Method == "initialize" && !session.initialized:
		if err := session.initialize(received.Params); err != nil {
			return session.refuse(received.ID, codeInvalidParams, "the parameters are invalid")
		}
		session.initialized = true
		return session.respond(received.ID, map[string]any{
			"capabilities": map[string]any{
				"positionEncoding": "utf-16",
				"textDocumentSync": map[string]any{"openClose": true, "change": 0, "save": true},
				"workspace": map[string]any{
					"workspaceFolders": map[string]any{"supported": true, "changeNotifications": true},
				},
			},
			"serverInfo": map[string]any{"name": "ainfra", "version": session.options.Version},
		})
	case !session.initialized:
		return session.refuse(received.ID, codeNotInitialized, "the server is not initialized")
	case received.Method == "initialize":
		return session.refuse(received.ID, codeInvalidRequest, "the server is already initialized")
	case received.Method == "shutdown":
		session.shutdown = true
		return session.respond(received.ID, nil)
	default:
		return session.refuse(received.ID, codeUnknownMethod, "the method is not supported")
	}
}

type folder struct {
	URI string `json:"uri"`
}

func (session *server) initialize(parameters json.RawMessage) error {
	var value struct {
		RootURI          string   `json:"rootUri"`
		WorkspaceFolders []folder `json:"workspaceFolders"`
	}
	if err := json.Unmarshal(parameters, &value); err != nil {
		return err
	}
	if len(value.WorkspaceFolders) == 0 && value.RootURI != "" {
		value.WorkspaceFolders = []folder{{URI: value.RootURI}}
	}
	session.addFolders(value.WorkspaceFolders)
	return nil
}

// addFolders keeps the session bounded once it had a workspace folder.
func (session *server) addFolders(folders []folder) {
	for _, added := range folders {
		if path, ok := filePath(added.URI); ok && !slices.Contains(session.folders, path) {
			session.folders = append(session.folders, path)
		}
	}
	session.bounded = session.bounded || len(folders) > 0
}

func (session *server) notification(received message) error {
	switch received.Method {
	case "textDocument/didOpen", "textDocument/didSave":
		var value struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(received.Params, &value) != nil {
			return nil
		}
		path, ok := filePath(value.TextDocument.URI)
		if !ok {
			return nil
		}
		session.uris[path] = value.TextDocument.URI
		return session.checkFile(path)
	case "workspace/didChangeWorkspaceFolders":
		var value struct {
			Event struct {
				Added   []folder `json:"added"`
				Removed []folder `json:"removed"`
			} `json:"event"`
		}
		if json.Unmarshal(received.Params, &value) != nil {
			return nil
		}
		for _, removed := range value.Event.Removed {
			if path, ok := filePath(removed.URI); ok {
				session.folders = slices.DeleteFunc(session.folders, func(known string) bool { return known == path })
			}
		}
		session.addFolders(value.Event.Added)
		return session.forgetOutside()
	}
	return nil
}

// forgetOutside removes the findings of directories that no workspace folder
// contains any more.
func (session *server) forgetOutside() error {
	if !session.bounded {
		return nil
	}
	var paths []string
	for directory, files := range session.findings {
		if slices.ContainsFunc(session.folders, func(folder string) bool { return inside(folder, directory) }) {
			continue
		}
		for path := range files {
			paths = append(paths, path)
		}
		delete(session.findings, directory)
	}
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		if err := session.publish(path); err != nil {
			return err
		}
	}
	return nil
}

func (session *server) respond(id *json.RawMessage, result any) error {
	return writeMessage(session.writer, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (session *server) refuse(id *json.RawMessage, code int, text string) error {
	return writeMessage(session.writer, map[string]any{"jsonrpc": "2.0", "id": id,
		"error": responseError{Code: code, Message: text}})
}

// checkFile checks the contract directory of a file, and every directory whose
// last check had a finding for it.
func (session *server) checkFile(path string) error {
	var directories []string
	if directory, _ := session.contract(path); directory != "" {
		directories = append(directories, directory)
	}
	for directory, files := range session.findings {
		if len(files[path]) > 0 && !slices.Contains(directories, directory) {
			directories = append(directories, directory)
		}
	}
	slices.Sort(directories)
	for _, directory := range directories {
		if err := session.checkDirectory(directory); err != nil {
			return err
		}
	}
	return nil
}

var contractKinds = []struct{ file, kind string }{
	{file: "ainfra-template.yaml", kind: "template"},
	{file: "ainfra.yaml", kind: "deployment"},
}

func contractIn(directory string) (path, kind string) {
	for _, contract := range contractKinds {
		candidate := filepath.Join(directory, contract.file)
		if info, err := os.Lstat(candidate); err == nil && !info.IsDir() {
			return candidate, contract.kind
		}
	}
	return "", ""
}

// contract returns the nearest directory with a contract file, up to the
// workspace folder of the file.
func (session *server) contract(path string) (directory, kind string) {
	directory = filepath.Dir(path)
	boundary := ""
	for _, folder := range session.folders {
		if inside(folder, path) && len(folder) > len(boundary) {
			boundary = folder
		}
	}
	if boundary == "" {
		if session.bounded {
			return "", ""
		}
		boundary = directory
	}
	for {
		if _, kind := contractIn(directory); kind != "" {
			return directory, kind
		}
		parent := filepath.Dir(directory)
		if directory == boundary || parent == directory {
			return "", ""
		}
		directory = parent
	}
}

func inside(directory, path string) bool {
	relative, err := filepath.Rel(directory, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func (session *server) checkDirectory(directory string) error {
	manifest, kind := contractIn(directory)
	files, lines := map[string][]lspDiagnostic{}, map[string][][]byte{}
	if kind != "" {
		findings, err := session.options.Check(kind, directory)
		if err != nil {
			_, _ = fmt.Fprintf(session.options.Problems, "check %s: %s\n", directory, err)
			return nil
		}
		for _, finding := range findings {
			if finding.Status != "" && finding.Status != "fail" && finding.Status != "warning" {
				continue
			}
			path := findingFile(directory, finding.Path)
			if path == "" {
				path, finding.Line = manifest, 0
			}
			if _, read := lines[path]; !read && finding.Line > 0 {
				lines[path] = readLines(path)
			}
			files[path] = append(files[path], convert(lines[path], finding))
		}
	}
	changed := map[string]bool{}
	for path := range session.findings[directory] {
		changed[path] = true
	}
	for path := range files {
		changed[path] = true
	}
	// The editor learns that an opened contract is correct.
	if manifest != "" {
		changed[manifest] = true
	}
	session.findings[directory] = files
	paths := make([]string, 0, len(changed))
	for path := range changed {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		if err := session.publish(path); err != nil {
			return err
		}
	}
	return nil
}

// publish sends all findings of a file. A template check and the check of its
// example deployment can both have findings for the same file.
func (session *server) publish(path string) error {
	directories := make([]string, 0, len(session.findings))
	for directory := range session.findings {
		directories = append(directories, directory)
	}
	slices.Sort(directories)
	diagnostics := []lspDiagnostic{}
	for _, directory := range directories {
		for _, value := range session.findings[directory][path] {
			if !slices.Contains(diagnostics, value) {
				diagnostics = append(diagnostics, value)
			}
		}
	}
	uri := session.uris[path]
	if uri == "" {
		uri = (&url.URL{Scheme: "file", Path: path}).String()
	}
	return writeMessage(session.writer, map[string]any{"jsonrpc": "2.0",
		"method": "textDocument/publishDiagnostics",
		"params": map[string]any{"uri": uri, "diagnostics": diagnostics}})
}

func filePath(uri string) (string, bool) {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "file" || (parsed.Host != "" && parsed.Host != "localhost") ||
		!filepath.IsAbs(parsed.Path) {
		return "", false
	}
	return filepath.Clean(parsed.Path), true
}
