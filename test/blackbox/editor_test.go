package blackbox_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/internal/contracts"
)

const (
	editorSpecification = "../../docs/specs/editor-integration/v1"
	ainfraExamples      = "../../docs/specs/ainfra/v2/examples"
)

type finding struct {
	Code       string `json:"code"`
	Severity   string `json:"severity"`
	Status     string `json:"status"`
	Message    string `json:"message"`
	Path       string `json:"path"`
	Line       int    `json:"line"`
	Column     int    `json:"column"`
	NextAction string `json:"nextAction"`
}

type doctorEnvelope struct {
	Result *struct {
		Findings []finding `json:"findings"`
	} `json:"result"`
	Diagnostics []finding `json:"diagnostics"`
}

func runAinfra(t *testing.T, environment []string, arguments ...string) (stdout, stderr string, exit int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, arguments...)
	command.Dir = t.TempDir()
	command.Env = append([]string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}, environment...)
	var out, problems bytes.Buffer
	command.Stdout, command.Stderr = &out, &problems
	err := command.Run()
	var failed *exec.ExitError
	if err != nil && !errors.As(err, &failed) {
		t.Fatal(err)
	}
	return out.String(), problems.String(), command.ProcessState.ExitCode()
}

// examples copies the deployment and the template of ainfra@v2.
func examples(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(root, os.DirFS(ainfraExamples)); err != nil {
		t.Fatal(err)
	}
	return root
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorNamesThePositionOfEveryCase(t *testing.T) {
	cases := regexp.MustCompile(`(?m)^file = "(.+)"\nkind = "(.+)"\npositions = \[(.+)\]\ncode = "(.+)"\nexit = (\d)$`).
		FindAllStringSubmatch(readFile(t, filepath.Join(editorSpecification, "interfaces.toml")), -1)
	fixtures, err := filepath.Glob(filepath.Join(editorSpecification, "fixtures/manifests/*"))
	if err != nil || len(cases) != len(fixtures) {
		t.Fatalf("%d cases for %d fixtures: %v", len(cases), len(fixtures), err)
	}
	for _, test := range cases {
		t.Run(filepath.Base(test[1]), func(t *testing.T) {
			root := examples(t)
			directory, name := filepath.Join(root, "deployment"), "ainfra.yaml"
			if test[2] == "template" {
				directory, name = filepath.Join(root, "template-example"), "ainfra-template.yaml"
			}
			manifest := filepath.Join(directory, name)
			writeFile(t, manifest, readFile(t, filepath.Join(editorSpecification, test[1])))
			stdout, _, exit := runAinfra(t, nil, "doctor", test[2], directory, "--format", "json")
			var envelope doctorEnvelope
			if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
				t.Fatal(err)
			}
			var positions, texts []string
			for _, value := range envelope.Diagnostics {
				if value.Path != manifest || value.Code != test[4] {
					t.Fatalf("path = %q, code = %s", value.Path, value.Code)
				}
				position := strconv.Itoa(value.Line)
				if value.Column > 0 {
					position += ":" + strconv.Itoa(value.Column)
				}
				positions = append(positions, strconv.Quote(position))
				texts = append(texts, value.Code+": "+value.Message+"\n  at "+manifest+":"+position+"\n")
			}
			if got := strings.Join(positions, ", "); got != test[3] {
				t.Fatalf("positions = %s, want %s\n%s", got, test[3], stdout)
			}
			_, stderr, textExit := runAinfra(t, nil, "doctor", test[2], directory)
			if strconv.Itoa(exit) != test[5] || textExit != exit || !strings.HasPrefix(stderr, strings.Join(texts, "")) {
				t.Fatalf("text differs (exit %d and %d): %s", exit, textExit, stderr)
			}
		})
	}
}

func TestDoctorNamesTheFileOfATemplateFinding(t *testing.T) {
	for file, removed := range map[string]string{
		"README.md": "Teardown", "docs/variables.md": "## Cross-variable rules",
	} {
		directory := filepath.Join(examples(t), "template-example")
		path := filepath.Join(directory, file)
		pattern := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(removed))
		writeFile(t, path, pattern.ReplaceAllString(readFile(t, path), "x"))
		stdout, _, _ := runAinfra(t, nil, "doctor", "template", directory, "--format", "json")
		var envelope doctorEnvelope
		if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
			t.Fatal(err)
		}
		if len(envelope.Diagnostics) != 1 || envelope.Diagnostics[0].Path != path {
			t.Fatalf("%s: %+v", file, envelope.Diagnostics)
		}
	}
}

func TestSchemaExport(t *testing.T) {
	parent := t.TempDir()
	destination := filepath.Join(parent, "schemas")
	stdout, stderr, exit := runAinfra(t, nil, "schema", "export", "--to", destination, "--format", "json")
	var envelope struct {
		Result struct {
			Files []struct{ Name, Digest string } `json:"files"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil || exit != 0 {
		t.Fatalf("exit %d, %v: %s", exit, err, stderr)
	}
	var names, sums []string
	for _, file := range envelope.Result.Files {
		names = append(names, file.Name)
		sums = append(sums, strings.TrimPrefix(file.Digest, "sha256:")+"  "+file.Name)
	}
	bundle := regexp.MustCompile(`(?s)\[bundle\]\nfiles = \[\n(.+?)\n\]`).
		FindStringSubmatch(readFile(t, filepath.Join(editorSpecification, "interfaces.toml")))[1]
	// Later specifications add schemas, but the published ones stay.
	want := append(contracts.Schemas(), contracts.SchemaCatalogName)
	slices.Sort(want)
	for _, name := range regexp.MustCompile(`[a-z.-]+\.json`).FindAllString(bundle, -1) {
		if !slices.Contains(want, name) {
			t.Errorf("%s is missing in the bundle", name)
		}
	}
	entries, err := os.ReadDir(destination)
	if err != nil || !slices.Equal(names, want) || len(entries) != len(want) {
		t.Fatalf("files = %v, want %v; %d entries: %v", names, want, len(entries), err)
	}
	check := exec.Command("sha256sum", "--check", "--quiet")
	check.Dir, check.Stdin = destination, strings.NewReader(strings.Join(sums, "\n")+"\n")
	if output, err := check.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if readFile(t, filepath.Join(destination, "catalog.json")) !=
		readFile(t, filepath.Join(editorSpecification, "examples/catalog.json")) {
		t.Fatal("the catalog differs from the specification")
	}
	empty := filepath.Join(parent, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []string{destination, empty, filepath.Join(parent, "missing", "schemas")} {
		_, stderr, exit := runAinfra(t, nil, "schema", "export", "--to", refused)
		if exit != 2 || !strings.HasPrefix(stderr, "AINFRA-E8101: ") {
			t.Fatalf("%s: exit %d: %s", refused, exit, stderr)
		}
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 2 {
		t.Fatalf("a refused export left files: %v %v", entries, err)
	}
}

func TestShellCompletion(t *testing.T) {
	drivers := map[string]string{
		"bash": `source "$1"; shift; COMP_WORDS=("$@"); COMP_CWORD=$(($# - 1)); _ainfra; printf '%s\n' "${COMPREPLY[@]}"`,
		"zsh": `compdef() { :; }; source "$1"; shift
_describe() { print -rl -- ${${(P)@[-1]}%%:*}; }; compadd() { shift; print -rl -- "$@"; }
_files() { print -rl -- ${PREFIX}*(N); }; compset() { PREFIX=${PREFIX#*=}; }
words=("$@"); CURRENT=$#; PREFIX=${words[-1]}; _ainfra`,
		"fish": `source $argv[1]; complete -C (string join ' ' -- $argv[2..-1]) | string replace -r '\t.*' ''`,
	}
	for shell, driver := range drivers {
		t.Run(shell, func(t *testing.T) {
			executable, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s is not installed", shell)
			}
			directory := t.TempDir()
			script, stderr, exit := runAinfra(t, nil, "completion", shell)
			if exit != 0 {
				t.Fatal(stderr)
			}
			writeFile(t, filepath.Join(directory, "script"), script)
			writeFile(t, filepath.Join(directory, "settings.yaml"), "")
			// A program with the same name must never be started.
			fake := "#!/bin/sh\necho called >>'" + directory + "/called'\n"
			if err := os.WriteFile(filepath.Join(directory, "ainfra"), []byte(fake), 0o700); err != nil { // #nosec G306 -- a program.
				t.Fatal(err)
			}
			complete := func(words ...string) []string {
				arguments := append([]string{"-c", driver}, "script")
				if shell != "fish" {
					arguments = []string{"-c", driver, shell, "script"}
				}
				command := exec.Command(executable, append(append(arguments, "ainfra"), words...)...)
				command.Dir = directory
				command.Env = []string{"HOME=" + directory, "PATH=" + directory + ":" + os.Getenv("PATH"), "TERM=dumb", "LC_ALL=C.UTF-8"}
				output, err := command.CombinedOutput()
				var failed *exec.ExitError
				if err != nil && !errors.As(err, &failed) {
					t.Fatal(err)
				}
				return strings.Fields(string(output))
			}
			for _, test := range []struct {
				words, want, not []string
			}{
				{words: []string{""}, want: []string{"doctor", "plan", "schema", "completion"}, not: []string{"--format"}},
				{words: []string{"doctor", ""}, want: []string{"all", "deployment", "template", "run", "environment"}, not: []string{"plan"}},
				{words: []string{"help", "doctor", ""}, want: []string{"template"}, not: []string{"plan"}},
				{words: []string{"--format", "json", "doctor", ""}, want: []string{"template"}, not: []string{"text"}},
				{words: []string{"plan", "--"}, want: []string{"--destroy", "--config", "--project", "--format"}, not: []string{"--run"}},
				{words: []string{"plan", "--format", ""}, want: []string{"text", "json"}, not: []string{"--format"}},
				{words: split(shell, "plan", "--format", "j"), want: []string{map[bool]string{true: "--format=json", false: "json"}[shell == "fish"]}},
				{words: []string{"logs", "--source", ""}, want: []string{"ainfra", "opentofu", "ansible-runner"}},
				{words: []string{"plan", "--config", "s"}, want: []string{"settings.yaml"}},
				{words: []string{"completion", ""}, want: []string{"bash", "zsh", "fish"}},
			} {
				got := complete(test.words...)
				for _, want := range test.want {
					if !slices.Contains(got, want) {
						t.Errorf("%q: %q is missing in %q", test.words, want, got)
					}
				}
				for _, not := range test.not {
					if slices.Contains(got, not) {
						t.Errorf("%q: %q must not be offered", test.words, not)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(directory, "called")); err == nil {
				t.Error("completion started ainfra")
			}
		})
	}
	if _, stderr, exit := runAinfra(t, nil, "completion", "powershell"); exit != 2 {
		t.Fatalf("exit %d: %s", exit, stderr)
	}
}

// split returns --option=value in the words that the shell passes on.
func split(shell, command, option, value string) []string {
	if shell == "bash" {
		return []string{command, option, "=", value}
	}
	return []string{command, option + "=" + value}
}

type editorClient struct {
	t       *testing.T
	command *exec.Cmd
	input   io.WriteCloser
	output  *bufio.Reader
	stderr  *bytes.Buffer
}

type editorMessage struct {
	ID     *int            `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
	Params struct {
		URI         string             `json:"uri"`
		Diagnostics []editorDiagnostic `json:"diagnostics"`
	} `json:"params"`
}

type editorDiagnostic struct {
	Range struct {
		Start struct{ Line, Character int } `json:"start"`
		End   struct{ Line, Character int } `json:"end"`
	} `json:"range"`
	Severity int    `json:"severity"`
	Code     string `json:"code"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

func startEditor(t *testing.T, environment ...string) *editorClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, binary, "editor", "serve", "--stdio")
	command.Dir = t.TempDir()
	command.Env = append([]string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}, environment...)
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	client := &editorClient{t: t, command: command, input: input, output: bufio.NewReader(output), stderr: &bytes.Buffer{}}
	command.Stderr = client.stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	return client
}

func (client *editorClient) send(value map[string]any) {
	client.t.Helper()
	value["jsonrpc"] = "2.0"
	body, err := json.Marshal(value)
	if err != nil {
		client.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(client.input, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		client.t.Fatal(err)
	}
}

func (client *editorClient) receive() editorMessage {
	client.t.Helper()
	header, err := textproto.NewReader(client.output).ReadMIMEHeader()
	if err != nil {
		client.t.Fatalf("read a message: %v: %s", err, client.stderr)
	}
	length, err := strconv.Atoi(header.Get("Content-Length"))
	if err != nil {
		client.t.Fatal(err)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(client.output, body); err != nil {
		client.t.Fatal(err)
	}
	var value editorMessage
	if err := json.Unmarshal(body, &value); err != nil {
		client.t.Fatal(err)
	}
	return value
}

func (client *editorClient) initialize(folders ...string) {
	client.t.Helper()
	values := []map[string]any{}
	for _, folder := range folders {
		values = append(values, map[string]any{"uri": "file://" + folder, "name": "test"})
	}
	client.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
		"processId": nil, "rootUri": nil, "capabilities": map[string]any{}, "workspaceFolders": values}})
	if answer := client.receive(); answer.ID == nil || *answer.ID != 1 || answer.Error != nil {
		client.t.Fatalf("initialize: %+v", answer)
	}
	client.send(map[string]any{"method": "initialized", "params": map[string]any{}})
}

func (client *editorClient) document(event, path string) {
	client.t.Helper()
	client.send(map[string]any{"method": "textDocument/" + event, "params": map[string]any{
		"textDocument": map[string]any{"uri": "file://" + path, "languageId": "yaml", "version": 1,
			"text": "unsaved: text"}}})
}

// quiet proves that nothing was published: the next answer is to this request.
func (client *editorClient) quiet() {
	client.t.Helper()
	client.send(map[string]any{"id": 99, "method": "textDocument/hover", "params": map[string]any{}})
	if answer := client.receive(); answer.ID == nil || *answer.ID != 99 || answer.Error == nil || answer.Error.Code != -32601 {
		client.t.Fatalf("unexpected message: %+v", answer)
	}
}

func (client *editorClient) wait(exit int) {
	client.t.Helper()
	_ = client.input.Close()
	_, _ = io.Copy(io.Discard, client.output)
	_ = client.command.Wait()
	if got := client.command.ProcessState.ExitCode(); got != exit {
		client.t.Fatalf("exit = %d, want %d: %s", got, exit, client.stderr)
	}
}

func TestEditorServerShowsAndRemovesFindings(t *testing.T) {
	root := examples(t)
	directory := filepath.Join(root, "template-example")
	manifest := filepath.Join(directory, "ainfra-template.yaml")
	correct := readFile(t, manifest)
	// The emoji needs two UTF-16 units, but is one character for doctor.
	wrong := strings.Replace(correct, "metadata:\n  name: template-example\n  version: 1.0.0",
		"metadata: {name: template-example, description: 😀, version: wrong}\nx-end:", 1)
	wrong = strings.Replace(wrong, "\nx-end:\n  description: Provider-free localhost conformance example for ainfra v1", "", 1)
	writeFile(t, manifest, wrong)
	recorder := filepath.Join(t.TempDir(), "started")
	tools := t.TempDir()
	for _, name := range []string{"tofu", "ansible-playbook", "ansible-runner", "sops"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\necho x >>'"+recorder+"'\n"), 0o700); err != nil { // #nosec G306 -- a program.
			t.Fatal(err)
		}
	}
	client := startEditor(t, "AINFRA_PROJECT="+filepath.Join(root, "deployment"), "PATH="+tools+":"+os.Getenv("PATH"))
	client.initialize(root)
	client.document("didOpen", manifest)
	shown := client.receive().Params
	if shown.URI != "file://"+manifest || len(shown.Diagnostics) != 1 {
		t.Fatalf("published %+v", shown)
	}
	value := shown.Diagnostics[0]
	line := strings.Split(wrong, "\n")[2]
	if value.Range.Start.Line != 2 || value.Range.Start.Character != strings.Index(line, "wrong")-4+2 ||
		value.Range.End.Line != 2 || value.Range.End.Character != len(line)-4+2 {
		t.Fatalf("range = %+v in %q", value.Range, line)
	}
	stdout, _, _ := runAinfra(t, nil, "doctor", "template", directory, "--format", "json")
	var envelope doctorEnvelope
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	expected := envelope.Diagnostics[0]
	if value.Source != "ainfra" || value.Severity != 1 || value.Code != expected.Code ||
		value.Message != expected.Message+"\n"+expected.NextAction {
		t.Fatalf("diagnostic = %+v, want %+v", value, expected)
	}
	writeFile(t, manifest, correct)
	client.document("didSave", manifest)
	if shown = client.receive().Params; shown.URI != "file://"+manifest || len(shown.Diagnostics) != 0 {
		t.Fatalf("published %+v", shown)
	}

	// A finding of the template in its example is removed with the example.
	example := filepath.Join(directory, "examples", "minimal", "ainfra.yaml")
	saved := readFile(t, example)
	writeFile(t, example, saved+"unknown: true\n")
	client.document("didSave", filepath.Join(directory, "README.md"))
	first, second := client.receive().Params, client.receive().Params
	if first.URI != "file://"+manifest || len(first.Diagnostics) != 0 ||
		second.URI != "file://"+example || len(second.Diagnostics) != 1 {
		t.Fatalf("published %+v and %+v", first, second)
	}
	writeFile(t, example, saved)
	client.document("didSave", example)
	// Both directories are checked: the example, and the template that had a
	// finding for it. The last message for a file replaces the earlier ones.
	latest := map[string][]editorDiagnostic{}
	for range 3 {
		update := client.receive().Params
		latest[update.URI] = update.Diagnostics
	}
	client.quiet()
	for _, value := range latest["file://"+example] {
		if strings.Contains(value.Message, "unknown field") {
			t.Fatalf("the corrected finding is still shown: %+v", value)
		}
	}
	if _, err := os.Stat(recorder); err == nil {
		t.Fatal("a check started a child tool")
	}
	client.send(map[string]any{"id": 2, "method": "shutdown"})
	if answer := client.receive(); answer.Error != nil || string(answer.Result) != "null" {
		t.Fatalf("shutdown: %+v", answer)
	}
	client.send(map[string]any{"method": "exit"})
	client.wait(0)
}

func TestEditorServerStaysInsideTheWorkspace(t *testing.T) {
	root := examples(t)
	client := startEditor(t)
	workspace := filepath.Join(root, "template-example", "docs")
	client.initialize(workspace)
	client.document("didOpen", filepath.Join(workspace, "variables.md"))
	client.document("didOpen", filepath.Join(root, "deployment", "ainfra.yaml"))
	client.quiet()
	client.send(map[string]any{"method": "workspace/didChangeWorkspaceFolders", "params": map[string]any{
		"event": map[string]any{"added": []map[string]any{{"uri": "file://" + root, "name": "all"}}, "removed": []any{}}}})
	client.document("didOpen", filepath.Join(root, "deployment", "terraform.tfvars"))
	published := []string{client.receive().Params.URI, client.receive().Params.URI}
	want := []string{"file://" + filepath.Join(root, "deployment", "ainfra.lock"),
		"file://" + filepath.Join(root, "deployment", "ainfra.yaml")}
	if !slices.Equal(published, want) {
		t.Fatalf("published %q", published)
	}
	client.quiet()
	client.send(map[string]any{"method": "workspace/didChangeWorkspaceFolders", "params": map[string]any{
		"event": map[string]any{"added": []any{}, "removed": []map[string]any{
			{"uri": "file://" + root, "name": "all"}, {"uri": "file://" + workspace, "name": "test"}}}}})
	for range want {
		if update := client.receive().Params; len(update.Diagnostics) != 0 {
			t.Fatalf("a finding of a removed folder stays: %+v", update)
		}
	}
	client.document("didSave", filepath.Join(root, "deployment", "ainfra.yaml"))
	client.quiet()
	client.send(map[string]any{"method": "exit"})
	client.wait(1)
}

func TestEditorServerRefusesBrokenInput(t *testing.T) {
	for name, input := range map[string]string{
		"too long":          "Content-Length: 16777217\r\n\r\n",
		"no length":         "Content-Type: x\r\n\r\n{}",
		"no header":         "hello\r\n\r\n",
		"long header":       strings.Repeat("x", 9000),
		"incomplete header": "Content-Length: 2\r\n",
		"incomplete body":   "Content-Length: 20\r\n\r\n{}",
	} {
		t.Run(name, func(t *testing.T) {
			client := startEditor(t)
			if _, err := io.WriteString(client.input, input); err != nil {
				t.Fatal(err)
			}
			client.wait(1)
			if !strings.Contains(client.stderr.String(), "AINFRA-E8102: ") {
				t.Fatalf("stderr = %s", client.stderr)
			}
		})
	}
	if _, _, exit := runAinfra(t, nil, "editor", "serve"); exit != 2 {
		t.Fatalf("exit without --stdio = %d", exit)
	}
}
