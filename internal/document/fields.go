package document

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	mergeTag = "!!merge"
	// MaximumProblems bounds the work for a hostile file.
	MaximumProblems = 100
	maximumSteps    = 100_000
)

// Problem is a field that does not fit its struct. The message can name a
// field, but never quotes a value.
type Problem struct {
	Node    *yaml.Node
	Message string
	// Unknown reports that the message names a field of the file.
	Unknown bool
}

type fieldWalk struct {
	problems []Problem
	merged   map[*yaml.Node]bool
	steps    int
}

// Fields compares a node with the type of value. The decoder stops in a
// mapping at the first repeated field; this finds the others too.
func Fields(node *yaml.Node, value any) []Problem {
	walk := &fieldWalk{merged: map[*yaml.Node]bool{}}
	walk.value(node, reflect.TypeOf(value))
	slices.SortStableFunc(walk.problems, func(left, right Problem) int {
		if left.Node.Line != right.Node.Line {
			return left.Node.Line - right.Node.Line
		}
		return left.Node.Column - right.Node.Column
	})
	return walk.problems
}

func (walk *fieldWalk) report(problem Problem) {
	if len(walk.problems) < MaximumProblems {
		walk.problems = append(walk.problems, problem)
	}
}

func (walk *fieldWalk) value(node *yaml.Node, kind reflect.Type) {
	for kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	walk.steps++
	for depth := 0; node != nil && node.Kind == yaml.AliasNode && depth < 20; depth++ {
		node = node.Alias
	}
	if node == nil || walk.steps > maximumSteps || kind == reflect.TypeFor[yaml.Node]() ||
		(node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return
	}
	switch kind.Kind() {
	case reflect.Struct:
		if node.Kind != yaml.MappingNode {
			walk.report(Problem{Node: node, Message: "a mapping is required here"})
			return
		}
		walk.mapping(node, kind)
	case reflect.Slice:
		if node.Kind != yaml.SequenceNode {
			walk.report(Problem{Node: node, Message: "a list is required here"})
			return
		}
		for _, entry := range node.Content {
			walk.value(entry, kind.Elem())
		}
	default:
		if node.Kind != yaml.ScalarNode {
			walk.report(Problem{Node: node, Message: "a single value is required here"})
		}
	}
}

func (walk *fieldWalk) mapping(node *yaml.Node, kind reflect.Type) {
	fields := map[string]reflect.Type{}
	for index := range kind.NumField() {
		field := kind.Field(index)
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if field.IsExported() && name != "" && name != "-" {
			fields[name] = field.Type
		}
	}
	seen := map[string]bool{}
	for index := 0; index+1 < len(node.Content); index += 2 {
		key, value := node.Content[index], node.Content[index+1]
		if key.Tag == mergeTag {
			walk.merge(value, kind)
			continue
		}
		field, known := fields[key.Value]
		switch {
		case key.Kind != yaml.ScalarNode:
			walk.report(Problem{Node: key, Message: "a field name is required here"})
		case seen[key.Value]:
			walk.report(Problem{Node: key, Message: fmt.Sprintf("repeated field %q", key.Value), Unknown: !known})
		case !known:
			walk.report(Problem{Node: key, Message: fmt.Sprintf("unknown field %q", key.Value), Unknown: true})
		default:
			walk.value(value, field)
		}
		seen[key.Value] = true
	}
}

// merge checks every merged mapping once, so that nested references cannot
// multiply the work.
func (walk *fieldWalk) merge(node *yaml.Node, kind reflect.Type) {
	if walk.merged[node] {
		return
	}
	walk.merged[node] = true
	switch node.Kind {
	case yaml.AliasNode:
		walk.merge(node.Alias, kind)
	case yaml.SequenceNode:
		for _, entry := range node.Content {
			walk.merge(entry, kind)
		}
	case yaml.MappingNode:
		walk.mapping(node, kind)
	}
}
