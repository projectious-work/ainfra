package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/projectious-work/ainfra/internal/credential"
	documentfile "github.com/projectious-work/ainfra/internal/document"
	"go.yaml.in/yaml/v3"
)

// ErrUnsafeEdit reports a manifest that ainfra cannot change by inserting
// lines. The operator has to add the binding by hand.
var ErrUnsafeEdit = errors.New("ainfra.yaml cannot be edited safely; add the binding to spec.credentialBindings by hand")

// ManifestEdit inserts lines into ainfra.yaml and keeps every existing byte.
type ManifestEdit struct {
	before []byte
	offset int
	insert []byte
}

// PlanBindings plans the insertion of new credential bindings. It returns nil
// when the manifest already contains all of them.
func PlanBindings(contents []byte, bindings map[string]string) (*ManifestEdit, error) {
	document, existing, err := manifestBindings(contents)
	if err != nil {
		return nil, err
	}
	var names []string
	for name, profile := range bindings {
		if current, bound := existing[name]; !bound {
			names = append(names, name)
		} else if current != profile {
			return nil, fmt.Errorf("%w: the slot %q is already bound", ErrUnsafeEdit, name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	slices.Sort(names)
	edit, err := insertBindings(contents, names, bindings)
	if err != nil {
		return nil, err
	}
	// The result decides: only the bindings may differ.
	changed, merged, err := manifestBindings(edit.Contents())
	if err != nil {
		return nil, ErrUnsafeEdit
	}
	want := maps.Clone(existing)
	maps.Copy(want, bindings)
	document.Spec.CredentialBindings, changed.Spec.CredentialBindings = yaml.Node{}, yaml.Node{}
	if !maps.Equal(want, merged) || !reflect.DeepEqual(document, changed) {
		return nil, ErrUnsafeEdit
	}
	return edit, nil
}

func manifestBindings(contents []byte) (manifestDocument, map[string]string, error) {
	var document manifestDocument
	file, err := documentfile.Decode(ManifestName, "deployment manifest", contents, &document)
	if err != nil {
		return manifestDocument{}, nil, err
	}
	bindings, err := credential.ParseBindings(&document.Spec.CredentialBindings)
	if err != nil {
		return manifestDocument{}, nil, file.At("spec.credentialBindings", err)
	}
	return document, bindings, nil
}

func insertBindings(contents []byte, names []string, bindings map[string]string) (*ManifestEdit, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(contents, &root); err != nil || len(root.Content) != 1 || referenced(&root) {
		return nil, ErrUnsafeEdit
	}
	manifest := root.Content[0]
	key, spec := mappingEntry(manifest, "spec")
	if !blockMapping(manifest) || !blockMapping(spec) {
		return nil, ErrUnsafeEdit
	}
	newline := "\n"
	if bytes.Contains(contents, []byte("\r\n")) {
		newline = "\r\n"
	}
	column := spec.Content[0].Column - 1
	var text strings.Builder
	after := spec
	if _, current := mappingEntry(spec, "credentialBindings"); current != nil {
		if !blockMapping(current) {
			return nil, ErrUnsafeEdit
		}
		after, column = current, current.Content[0].Column-1
	} else {
		text.WriteString(strings.Repeat(" ", column) + "credentialBindings:" + newline)
		column += column - (key.Column - 1)
	}
	for _, name := range names {
		text.WriteString(strings.Repeat(" ", column) + scalar(name) + ": " + scalar(bindings[name]) + newline)
	}
	offset := lineEnd(contents, lastLine(after))
	insert := text.String()
	if offset == len(contents) && !bytes.HasSuffix(contents, []byte("\n")) {
		insert = newline + insert
	}
	return &ManifestEdit{before: contents, offset: offset, insert: []byte(insert)}, nil
}

// scalar quotes names that a YAML reader takes for a boolean or null.
func scalar(name string) string {
	switch name {
	case "true", "false", "null", "yes", "no", "on", "off":
		return `"` + name + `"`
	}
	return name
}

func referenced(node *yaml.Node) bool {
	return node.Kind == yaml.AliasNode || node.Anchor != "" || slices.ContainsFunc(node.Content, referenced)
}

func blockMapping(node *yaml.Node) bool {
	return node != nil && node.Kind == yaml.MappingNode && node.Style&yaml.FlowStyle == 0 && len(node.Content) > 0
}

func mappingEntry(node *yaml.Node, name string) (key, value *yaml.Node) {
	for index := 0; node.Kind == yaml.MappingNode && index+1 < len(node.Content); index += 2 {
		if node.Content[index].Value == name {
			return node.Content[index], node.Content[index+1]
		}
	}
	return nil, nil
}

// lastLine returns the line where the last value of a node starts.
func lastLine(node *yaml.Node) int {
	line := node.Line
	for _, child := range node.Content {
		line = max(line, lastLine(child))
	}
	return line
}

// lineEnd returns the offset behind the given line, counted from 1.
func lineEnd(contents []byte, line int) int {
	offset := 0
	for range line {
		next := bytes.IndexByte(contents[offset:], '\n')
		if next < 0 {
			return len(contents)
		}
		offset += next + 1
	}
	return offset
}

// Contents returns the complete changed manifest.
func (edit *ManifestEdit) Contents() []byte {
	return slices.Concat(edit.before[:edit.offset], edit.insert, edit.before[edit.offset:])
}

// Patch returns the change as a unified diff.
func (edit *ManifestEdit) Patch() string {
	const context = 3
	before := bytes.SplitAfter(edit.before[:edit.offset], []byte("\n"))
	after := bytes.SplitAfter(edit.before[edit.offset:], []byte("\n"))
	before, after = withoutEmptyEnd(before), withoutEmptyEnd(after)
	start := max(0, len(before)-context)
	leading, trailing := before[start:], after[:min(context, len(after))]
	inserted := withoutEmptyEnd(bytes.SplitAfter(edit.insert, []byte("\n")))

	const noEnd = "\\ No newline at end of file\n"
	var body strings.Builder
	oldLines, newLines := len(leading)+len(trailing), len(leading)+len(trailing)+len(inserted)
	for _, line := range leading {
		if bytes.HasSuffix(line, []byte("\n")) {
			body.WriteString(" " + string(line))
			continue
		}
		// The last line gets its line break from the insertion.
		body.WriteString("-" + string(line) + "\n" + noEnd + "+" + string(line) + string(inserted[0]))
		inserted = inserted[1:]
		newLines--
	}
	for _, line := range inserted {
		body.WriteString("+" + string(line))
	}
	for _, line := range trailing {
		body.WriteString(" " + string(line))
		if !bytes.HasSuffix(line, []byte("\n")) {
			body.WriteString("\n" + noEnd)
		}
	}
	return fmt.Sprintf("--- a/%s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n%s", ManifestName, ManifestName,
		start+1, oldLines, start+1, newLines, body.String())
}

func withoutEmptyEnd(lines [][]byte) [][]byte {
	if len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		return lines[:len(lines)-1]
	}
	return lines
}

// Write inserts the lines into the same file, because lifecycle operations hold
// their lock on that file. The caller holds the same lock. A failed write
// restores the file.
func (edit *ManifestEdit) Write(root string) error {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("open deployment root: %w", err)
	}
	defer func() { _ = directory.Close() }()
	file, err := directory.OpenFile(ManifestName, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open ainfra.yaml: %w", err)
	}
	current, err := io.ReadAll(file)
	if err == nil && !bytes.Equal(current, edit.before) {
		err = fmt.Errorf("%w: the file changed in the meantime", ErrUnsafeEdit)
	}
	if err == nil {
		err = edit.writeTo(file)
	}
	return errors.Join(err, file.Close())
}

func (edit *ManifestEdit) writeTo(file *os.File) error {
	size, offset := int64(len(edit.before)), int64(edit.offset)
	tail := slices.Concat(edit.insert, edit.before[edit.offset:])
	kept := len(tail) - len(edit.insert)
	// Growing the file first finds a full disk before a byte is replaced.
	_, err := file.WriteAt(tail[kept:], size)
	if err == nil {
		_, err = file.WriteAt(tail[:kept], offset)
	}
	if err == nil {
		err = file.Sync()
	}
	if err == nil {
		return nil
	}
	_, restoreErr := file.WriteAt(edit.before[edit.offset:], offset)
	return errors.Join(fmt.Errorf("write ainfra.yaml: %w", err), restoreErr, file.Truncate(size))
}
