// Package document decodes ainfra-owned YAML files strictly and keeps the
// position of every value, so that an error can name file, line, and column.
package document

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Error is a problem at one position of a file. Column is 0 for a problem of
// the YAML syntax, which has only a line.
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

// Errors returns every positioned problem in an error tree, in order, and the
// remaining causes, which have no position.
func Errors(err error) (located []*Error, others []error) {
	if err == nil {
		return nil, nil
	}
	if failure, ok := err.(*Error); ok { //nolint:errorlint // the tree is walked explicitly
		return []*Error{failure}, nil
	}
	switch wrapped := err.(type) { //nolint:errorlint // the tree is walked explicitly
	case interface{ Unwrap() []error }:
		for _, child := range wrapped.Unwrap() {
			found, rest := Errors(child)
			located, others = append(located, found...), append(others, rest...)
		}
		if len(located) > 0 {
			return located, others
		}
	case interface{ Unwrap() error }:
		if found, rest := Errors(wrapped.Unwrap()); len(found) > 0 {
			return found, rest
		}
	}
	return nil, []error{err}
}

// File is one decoded file.
type File struct {
	path     string
	contents []byte
	root     *yaml.Node
}

// Decode reads exactly one YAML document into value, a pointer to a struct. It
// refuses unknown and repeated fields and reports all of them in the order of
// the file. name describes the file in errors.
func Decode(path, name string, contents []byte, value any) (File, error) {
	file := File{path: path, contents: contents}
	documents, err := parse(contents)
	if err != nil {
		return file, fmt.Errorf("parse %s: %w", name, &Error{Path: path, Line: syntaxLine(contents, err),
			Cause: errors.New(syntaxMessage(err))})
	}
	if len(documents) == 0 {
		return file, fmt.Errorf("parse %s: %w", name,
			&Error{Path: path, Line: 1, Column: 1, Cause: errors.New("the file is empty")})
	}
	if len(documents) > 1 {
		return file, file.at(documents[1], fmt.Errorf("%s must contain exactly one document", name))
	}
	if len(documents[0].Content) == 1 {
		file.root = documents[0].Content[0]
	}
	if problems := Fields(file.root, value); len(problems) > 0 {
		failures := make([]error, len(problems))
		for index, problem := range problems {
			failures[index] = file.at(problem.Node, errors.New(problem.Message))
		}
		return file, fmt.Errorf("parse %s: %w", name, errors.Join(failures...))
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	if err := decoder.Decode(value); err != nil {
		// The message of the decoder would quote values of the file.
		return file, fmt.Errorf("parse %s: %w", name, file.at(file.root, errors.New("a value has the wrong type")))
	}
	return file, nil
}

func parse(contents []byte) ([]*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	var documents []*yaml.Node
	for {
		var next yaml.Node
		err := decoder.Decode(&next)
		if errors.Is(err, io.EOF) {
			return documents, nil
		}
		if err != nil {
			return nil, err
		}
		documents = append(documents, &next)
	}
}

func (file File) at(node *yaml.Node, err error) *Error {
	failure := &Error{Path: file.path, Line: 1, Column: 1, Cause: err}
	if node != nil && node.Line > 0 {
		failure.Line, failure.Column = physical(file.contents, node.Line, node.Column)
	}
	return failure
}

// At adds the position of a field to err. Field names are separated by dots,
// and a number selects a list entry. For a missing field, the position is the
// key of its nearest parent. An error that knows its position keeps it.
func (file File) At(field string, err error) error {
	if err == nil {
		return nil
	}
	if located, _ := Errors(err); len(located) > 0 {
		return err
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok { //nolint:errorlint // only a direct list is split
		failures := make([]error, 0, len(joined.Unwrap()))
		for _, child := range joined.Unwrap() {
			failures = append(failures, file.At(field, child))
		}
		return errors.Join(failures...)
	}
	var positioned interface{ Node() *yaml.Node }
	if errors.As(err, &positioned) && positioned.Node() != nil {
		return file.at(positioned.Node(), err)
	}
	return file.at(Find(file.root, strings.Split(field, ".")...), err)
}

// Find returns the value of a field, the key of its nearest parent, or nil.
func Find(node *yaml.Node, field ...string) *yaml.Node {
	var key *yaml.Node
	for _, name := range field {
		next, nextKey := child(node, name, 0)
		if next == nil {
			return key
		}
		node, key = next, nextKey
	}
	return node
}

// child follows aliases and merge keys. The depth ends reference cycles.
func child(node *yaml.Node, name string, depth int) (value, key *yaml.Node) {
	if node == nil || depth > 20 {
		return nil, nil
	}
	switch node.Kind {
	case yaml.AliasNode:
		return child(node.Alias, name, depth+1)
	case yaml.MappingNode:
		var merged *yaml.Node
		for index := 0; index+1 < len(node.Content); index += 2 {
			if node.Content[index].Tag == mergeTag {
				merged = node.Content[index+1]
			} else if node.Content[index].Value == name {
				return node.Content[index+1], node.Content[index]
			}
		}
		if merged != nil && merged.Kind == yaml.SequenceNode {
			for _, entry := range merged.Content {
				if value, key = child(entry, name, depth+1); value != nil {
					return value, key
				}
			}
			return nil, nil
		}
		return child(merged, name, depth+1)
	case yaml.SequenceNode:
		if index, err := strconv.Atoi(name); err == nil && index >= 0 && index < len(node.Content) {
			return node.Content[index], node.Content[index]
		}
	}
	return nil, nil
}
