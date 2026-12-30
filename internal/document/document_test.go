package document_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/document"
)

type sample struct {
	Name string   `yaml:"name"`
	List []string `yaml:"list"`
	Part struct {
		Value string `yaml:"value"`
	} `yaml:"part"`
}

func positions(contents string) []string {
	var value sample
	_, err := document.Decode("sample.yaml", "sample", []byte(contents), &value)
	located, _ := document.Errors(err)
	found := make([]string, len(located))
	for index, problem := range located {
		found[index] = fmt.Sprintf("%d:%d", problem.Line, problem.Column)
	}
	return found
}

func TestDecodeFindsEveryFieldProblem(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		contents string
		want     []string
	}{
		"correct":           {contents: "name: a\nlist: [b]\n", want: []string{}},
		"merge":             {contents: "part:\n  <<: {value: a, other: b}\n", want: []string{"2:18"}},
		"kinds":             {contents: "name: [a]\nlist: b\npart: c\n", want: []string{"1:7", "2:7", "3:7"}},
		"two documents":     {contents: "name: a\n---\nname: b\n", want: []string{"2:1"}},
		"empty":             {contents: "", want: []string{"1:1"}},
		"carriage return":   {contents: "name: a\rother: b\r", want: []string{"2:1"}},
		"separators":        {contents: "# a\u2028# b\u0085# c\nother: 1\n", want: []string{"2:1"}},
		"separator in line": {contents: "name: a # b\u2028other: 1\n", want: []string{"1:13"}},
		"control character": {contents: "name: a\nlist: \x01\n", want: []string{"2:0"}},
		"invalid UTF-8":     {contents: "name: a\n\nlist: \xff\n", want: []string{"3:0"}},
		"open quote":        {contents: "name: a\nlist: \"b\n", want: []string{"2:0"}},
	} {
		if got := positions(test.contents); !slices.Equal(got, test.want) {
			t.Errorf("%s: positions = %q, want %q", name, got, test.want)
		}
	}
}

func TestDecodeLimitsTheWork(t *testing.T) {
	t.Parallel()
	var many strings.Builder
	for index := range 5000 {
		fmt.Fprintf(&many, "field%d: 1\n", index)
	}
	if got := positions(many.String()); len(got) != document.MaximumProblems {
		t.Fatalf("%d problems", len(got))
	}
	// Each level refers to the one above ten times.
	bomb := "name: a\nb0: &b0 {x: 1}\n"
	for level := 1; level < 12; level++ {
		bomb += fmt.Sprintf("b%d: &b%d\n  <<: [%s]\n", level, level,
			strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*b%d, ", level-1), 10), ", "))
	}
	if got := positions(bomb + "part:\n  <<: *b11\n"); len(got) == 0 {
		t.Fatal("unknown fields were accepted")
	}
	if got := positions("name: a\nlist: \"b\n" + strings.Repeat("  c\n", 100_000)); !slices.Equal(got, []string{"2:0"}) {
		t.Fatalf("positions = %q", got)
	}
}
