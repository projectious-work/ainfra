package security

import (
	"strings"
	"unicode"
)

// Printable replaces control and formatting characters, which could change what
// a terminal shows. Line breaks and tabs stay.
func Printable(text string) string {
	return strings.Map(func(char rune) rune {
		if char != '\n' && char != '\t' && (unicode.IsControl(char) || unicode.Is(unicode.Cf, char)) {
			return unicode.ReplacementChar
		}
		return char
	}, text)
}
