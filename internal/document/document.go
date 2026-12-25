// Package document decodes ainfra-owned YAML files strictly and keeps the
// position of every value, so that an error can name file, line, and column.
package document

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	linePattern    = regexp.MustCompile(`(?s)^(?:yaml: )?line ([0-9]+): (.+)$`)
	unknownPattern = regexp.MustCompile(`^field (.+) not found in type \S+$`)
)

// Error is a problem at one position of a file. Column is 0 when the parser
// does not report it.
type Error struct {
	Path   string
	Line   int
	Column int
	Cause  error
}

// Error names the line. A diagnostic uses only the cause, because it has its
// own fields for the position.
func (failure *Error) Error() string {
	return fmt.Sprintf("line %d: %s", failure.Line, failure.Cause)
}

// Unwrap returns the cause, which can carry its own diagnostic code.
func (failure *Error) Unwrap() error { return failure.Cause }

// Errors returns every positioned problem in an error tree, in order.
func Errors(err error) []*Error {
	if failure, ok := err.(*Error); ok { //nolint:errorlint // the tree is walked explicitly
		return []*Error{failure}
	}
	var found []*Error
	switch wrapped := err.(type) { //nolint:errorlint // the tree is walked explicitly
	case interface{ Unwrap() []error }:
		for _, child := range wrapped.Unwrap() {
			found = append(found, Errors(child)...)
		}
	case interface{ Unwrap() error }:
		found = Errors(wrapped.Unwrap())
	}
	return found
}

// File is one decoded file.
type File struct {
	path string
	root *yaml.Node
}

// Decode reads exactly one YAML document into value. It refuses unknown and
// repeated fields and reports all of them. name describes the file in errors.
func Decode(path, name string, contents []byte, value any) (File, error) {
	file := File{path: path}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	if err := decoder.Decode(value); err != nil {
		if errors.Is(err, io.EOF) {
			err = errors.New("the file is empty")
		}
		return file, fmt.Errorf("parse %s: %w", name, file.parserErrors(err))
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); err == nil {
		return file, &Error{Path: path, Line: max(trailing.Line, 1), Column: trailing.Column,
			Cause: fmt.Errorf("%s must contain exactly one document", name)}
	} else if !errors.Is(err, io.EOF) {
		return file, fmt.Errorf("parse trailing %s: %w", name, file.parserErrors(err))
	}
	var root yaml.Node
	if err := yaml.Unmarshal(contents, &root); err != nil {
		return file, fmt.Errorf("parse %s: %w", name, file.parserErrors(err))
	}
	if len(root.Content) == 1 {
		file.root = root.Content[0]
	}
	return file, nil
}

func (file File) parserErrors(err error) error {
	messages := []string{err.Error()}
	var typeError *yaml.TypeError
	if errors.As(err, &typeError) {
		messages = typeError.Errors
	}
	failures := make([]error, len(messages))
	for index, message := range messages {
		failure := &Error{Path: file.path, Line: 1}
		if match := linePattern.FindStringSubmatch(message); match != nil {
			if line, parseErr := strconv.Atoi(match[1]); parseErr == nil && line > 0 {
				failure.Line = line
			}
			message = match[2]
		}
		if match := unknownPattern.FindStringSubmatch(message); match != nil {
			message = fmt.Sprintf("unknown field %q", match[1])
		}
		failure.Cause = errors.New(strings.TrimPrefix(message, "yaml: "))
		failures[index] = failure
	}
	if len(failures) == 1 {
		return failures[0]
	}
	return errors.Join(failures...)
}

// At adds the position of a field to err. Field names are separated by dots,
// and a number selects a list entry. For a missing field, the position is the
// key of its nearest parent. An error that knows its position keeps it.
func (file File) At(field string, err error) error {
	if err == nil {
		return nil
	}
	if len(Errors(err)) > 0 {
		return err
	}
	failure := &Error{Path: file.path, Line: 1, Column: 1, Cause: err}
	var positioned interface{ Position() (int, int) }
	if errors.As(err, &positioned) {
		if line, column := positioned.Position(); line > 0 {
			failure.Line, failure.Column = line, column
			return failure
		}
	}
	if node := find(file.root, strings.Split(field, ".")); node != nil {
		failure.Line, failure.Column = node.Line, node.Column
	}
	return failure
}

// find returns the value of a field, the key of its nearest parent, or nil.
func find(node *yaml.Node, field []string) *yaml.Node {
	var key *yaml.Node
	for _, name := range field {
		if node != nil && node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		next, nextKey := child(node, name)
		if next == nil {
			return key
		}
		node, key = next, nextKey
	}
	return node
}

func child(node *yaml.Node, name string) (value, key *yaml.Node) {
	if node == nil {
		return nil, nil
	}
	switch node.Kind {
	case yaml.MappingNode:
		for index := 0; index+1 < len(node.Content); index += 2 {
			if node.Content[index].Value == name {
				return node.Content[index+1], node.Content[index]
			}
		}
	case yaml.SequenceNode:
		if index, err := strconv.Atoi(name); err == nil && index >= 0 && index < len(node.Content) {
			return node.Content[index], node.Content[index]
		}
	}
	return nil, nil
}
