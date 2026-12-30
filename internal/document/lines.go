package document

import (
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const maximumSyntaxWork = 4 << 20

var linePattern = regexp.MustCompile(`(?s)^(?:yaml: )?(?:line ([0-9]+): )?(.+)$`)

func syntaxMessage(err error) string {
	if match := linePattern.FindStringSubmatch(err.Error()); match != nil {
		return match[2]
	}
	return err.Error()
}

// Lines splits a text at the line ends of the Language Server Protocol: LF,
// CRLF, and CR. The parts keep their line ends.
func Lines(contents []byte) [][]byte {
	var lines [][]byte
	start := 0
	for index := 0; index < len(contents); index++ {
		if contents[index] == '\r' && index+1 < len(contents) && contents[index+1] == '\n' {
			continue
		}
		if contents[index] == '\n' || contents[index] == '\r' {
			lines = append(lines, contents[start:index+1])
			start = index + 1
		}
	}
	return append(lines, contents[start:])
}

// lineReader hands out one line at a time and counts how many were needed.
type lineReader struct {
	lines [][]byte
	next  int
	rest  []byte
}

func (reader *lineReader) Read(target []byte) (int, error) {
	for len(reader.rest) == 0 {
		if reader.next == len(reader.lines) {
			return 0, io.EOF
		}
		reader.rest = reader.lines[reader.next]
		reader.next++
	}
	count := copy(target, reader.rest)
	reader.rest = reader.rest[count:]
	return count, nil
}

// syntaxLine returns the line after the longest valid beginning of the file.
// The parser itself names the start of the block that it could not finish,
// often far above the mistake. When the search takes too long, its line is used.
func syntaxLine(contents []byte, err error) int {
	lines := Lines(contents)
	reader := &lineReader{lines: lines}
	decoder := yaml.NewDecoder(reader)
	for {
		var ignored yaml.Node
		if decoder.Decode(&ignored) != nil {
			break
		}
	}
	length := 0
	for _, line := range lines[:reader.next] {
		length += len(line)
	}
	work := 0
	for count := reader.next - 1; count >= 0; count-- {
		length -= len(lines[count])
		work += length
		if work > maximumSyntaxWork {
			break
		}
		if _, err := parse(contents[:length]); err == nil {
			return count + 1
		}
	}
	if match := linePattern.FindStringSubmatch(err.Error()); match != nil {
		if line, parseErr := strconv.Atoi(match[1]); parseErr == nil && line > 0 && line <= len(lines) {
			return line
		}
	}
	return 1
}

// physical converts a position of the YAML parser. YAML also ends a line at
// three Unicode characters that no editor counts as a line end.
func physical(contents []byte, line, column int) (int, int) {
	if !bytes.ContainsAny(contents, "\u0085\u2028\u2029") {
		return line, column
	}
	currentLine, currentColumn, yamlLine := 1, 1, 1
	text := string(contents)
	for index := 0; index < len(text) && yamlLine < line; {
		character, size := utf8.DecodeRuneInString(text[index:])
		index += size
		currentColumn++
		switch {
		case character == '\n' || (character == '\r' && !strings.HasPrefix(text[index:], "\n")):
			currentLine, currentColumn, yamlLine = currentLine+1, 1, yamlLine+1
		case character == '\u0085' || character == '\u2028' || character == '\u2029':
			yamlLine++
		}
	}
	return currentLine, currentColumn + column - 1
}
