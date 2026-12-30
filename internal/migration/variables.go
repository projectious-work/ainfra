package migration

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/projectious-work/ainfra/internal/template"
)

// documentLimit bounds each document that a template supplies.
const documentLimit = 1 << 20

var (
	variableNamePattern = regexp.MustCompile("^`([A-Za-z_][A-Za-z0-9_]*)`$")
	deprecatedPattern   = regexp.MustCompile(`Deprecated since ([0-9]+\.[0-9]+\.[0-9]+)\b`)
	replacementPattern  = regexp.MustCompile("\\bUse `([A-Za-z_][A-Za-z0-9_]*)`")
	removalPattern      = regexp.MustCompile(`\bRemoval in ([0-9]+\.[0-9]+\.[0-9]+)\b`)
	delimiterPattern    = regexp.MustCompile(`^:?-+:?$`)
)

// comparedColumns are the columns whose change matters to a deployment.
var comparedColumns = []string{"Type or shape", "Default", "Valid values and constraints"}

// variable is one row of the standard variable reference.
type variable struct {
	required    bool
	cells       map[string]string
	deprecation string
}

// facts are the parts of a template that its manifest does not contain.
type facts struct {
	// variables maps an engine to its inputs. A missing engine is unreadable.
	variables     map[string]map[string]variable
	resultVersion string
}

func readFacts(contract template.Contract) facts {
	result := facts{variables: map[string]map[string]variable{}}
	if contents, err := readDocument(contract.Root, "docs/variables.md"); err == nil {
		for engine, heading := range map[string]string{
			engineTofu: "## OpenTofu variables", engineAnsible: "## Ansible variables",
		} {
			if parsed, ok := parseVariables(string(contents), heading); ok {
				result.variables[engine] = parsed
			}
		}
	}
	if contents, err := readDocument(contract.Root, "tests/fixtures/output.json"); err == nil {
		var fixture struct {
			SchemaVersion string `json:"schema_version"`
		}
		if json.Unmarshal(contents, &fixture) == nil &&
			(fixture.SchemaVersion == "1" || fixture.SchemaVersion == "2") {
			result.resultVersion = fixture.SchemaVersion
		}
	}
	return result
}

func readDocument(root, path string) ([]byte, error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = directory.Close() }()
	file, err := directory.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	contents, err := io.ReadAll(io.LimitReader(file, documentLimit+1))
	if err != nil {
		return nil, err
	}
	if len(contents) > documentLimit {
		return nil, errors.New("document is too large")
	}
	return bytes.ReplaceAll(contents, []byte("\r\n"), []byte("\n")), nil
}

// parseVariables reads the tables of one section. It reports false when the
// section does not follow the standard form. Code blocks and tables with
// another header, such as the fields of an object, do not count.
func parseVariables(document, heading string) (map[string]variable, bool) {
	inSection, found, standard, other, inTable := false, false, false, false, false
	fence := ""
	var header []string
	result := map[string]variable{}
	for line := range strings.SplitSeq(document, "\n") {
		line = strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if fence = openedFence(line); fence != "" {
			inTable = false
			continue
		}
		if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") {
			inSection = line == heading
			found = found || inSection
			inTable = false
			continue
		}
		if !inSection || !strings.HasPrefix(line, "|") {
			inTable = false
			continue
		}
		cells := splitRow(line)
		if !inTable {
			inTable, header = true, nil
			if standardHeader(cells) {
				header, standard = cells, true
			} else {
				other = true
			}
			continue
		}
		if header == nil || delimiterRow(cells) {
			continue
		}
		name, row, ok := parseRow(header, cells)
		if _, doubled := result[name]; !ok || doubled {
			return nil, false
		}
		result[name] = row
	}
	return result, found && (standard || !other)
}

func openedFence(line string) string {
	for _, mark := range []string{"`", "~"} {
		length := len(line) - len(strings.TrimLeft(line, mark))
		if length >= 3 && (mark == "~" || !strings.Contains(line[length:], mark)) {
			return line[:length]
		}
	}
	return ""
}

func splitRow(line string) []string {
	const escaped = "\x00"
	line = strings.ReplaceAll(line, `\|`, escaped)
	line = strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|")
	cells := strings.Split(line, "|")
	for index, cell := range cells {
		cells[index] = strings.TrimSpace(strings.ReplaceAll(cell, escaped, "|"))
	}
	return cells
}

func standardHeader(cells []string) bool {
	present := map[string]bool{}
	for _, cell := range cells {
		present[cell] = true
	}
	for _, column := range append([]string{"Name", "Required"}, comparedColumns...) {
		if !present[column] {
			return false
		}
	}
	return true
}

func delimiterRow(cells []string) bool {
	for _, cell := range cells {
		if !delimiterPattern.MatchString(cell) {
			return false
		}
	}
	return true
}

func parseRow(header, cells []string) (string, variable, bool) {
	if len(cells) != len(header) {
		return "", variable{}, false
	}
	row := variable{cells: map[string]string{}}
	for index, column := range header {
		row.cells[column] = cells[index]
		if match := deprecatedPattern.FindStringSubmatch(cells[index]); match != nil && row.deprecation == "" {
			row.deprecation = "deprecated since " + match[1]
			if use := replacementPattern.FindStringSubmatch(cells[index]); use != nil {
				row.deprecation += ", use " + use[1]
			}
			if removal := removalPattern.FindStringSubmatch(cells[index]); removal != nil {
				row.deprecation += ", removal in " + removal[1]
			}
		}
	}
	name := variableNamePattern.FindStringSubmatch(row.cells["Name"])
	if name == nil {
		return "", variable{}, false
	}
	switch row.cells["Required"] {
	case "yes":
		row.required = true
	case "no":
	default:
		return "", variable{}, false
	}
	return name[1], row, true
}
