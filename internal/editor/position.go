package editor

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/document"
)

// findingFile returns the file of a finding as the editor names it, or "" when
// the finding has no regular file inside the directory. Doctor resolves links
// in the directory; the editor may not.
func findingFile(directory, path string) string {
	if path == "" {
		return ""
	}
	if canonical, err := filepath.EvalSymlinks(directory); err == nil && inside(canonical, path) {
		if relative, err := filepath.Rel(canonical, path); err == nil {
			path = filepath.Join(directory, relative)
		}
	}
	if !inside(directory, path) {
		return ""
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

func convert(lines [][]byte, finding diagnostic.Diagnostic) lspDiagnostic {
	result := lspDiagnostic{Severity: 1, Code: finding.Code, Source: "ainfra", Message: finding.Message}
	if finding.Severity == diagnostic.SeverityWarning {
		result.Severity = 2
	}
	if finding.NextAction != "" {
		result.Message += "\n" + finding.NextAction
	}
	if finding.Line > 0 {
		text := ""
		if finding.Line <= len(lines) {
			text = string(lines[finding.Line-1])
		}
		result.Range = lineRange(text, finding.Line, finding.Column)
	}
	return result
}

// lineRange converts a position of doctor into the UTF-16 units of LSP. The
// range ends with the text of the line.
func lineRange(text string, line, column int) lspRange {
	characters := []rune(strings.TrimRightFunc(text, unicode.IsSpace))
	start := column - 1
	if column == 0 {
		start = 0
		for start < len(characters) && unicode.IsSpace(characters[start]) {
			start++
		}
	}
	start = min(start, len(characters))
	first := len(utf16.Encode(characters[:start]))
	last := len(utf16.Encode(characters))
	return lspRange{Start: lspPosition{Line: line - 1, Character: first},
		End: lspPosition{Line: line - 1, Character: last}}
}

func readLines(path string) [][]byte {
	file, err := os.Open(path) // #nosec G304 -- a regular file of the checked directory.
	if err != nil {
		return nil
	}
	contents, err := io.ReadAll(io.LimitReader(file, maximumMessage))
	_ = file.Close()
	if err != nil {
		return nil
	}
	return document.Lines(contents)
}
