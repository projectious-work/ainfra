package evidenceexport

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const redacted = "<redacted>"

// SecretPatterns are the shapes of a secret. They equal the interface catalog
// of the specification.
var SecretPatterns = []string{
	`-----BEGIN `,
	`(?:AKIA|ASIA)[0-9A-Z]{16}`,
	`gh[opsur]_[A-Za-z0-9]{20,}`,
	`github_pat_[A-Za-z0-9_]{20,}`,
	`glpat-[A-Za-z0-9_-]{16,}`,
	`xox[a-z]-[A-Za-z0-9-]{8,}`,
	`(?:^|[^A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}`,
	`hv[bsr]\.[A-Za-z0-9_-]{20,}`,
	`(?:^|[^A-Za-z0-9])[sbr]\.[A-Za-z0-9]{24,}`,
	`AGE-SECRET-KEY-1`,
	`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`,
	`[Bb]earer +[A-Za-z0-9._~+/=-]{8,}`,
	`://[^/@ ]*@`,
}

var secretPattern = regexp.MustCompile(strings.Join(SecretPatterns, "|"))

// redact replaces a whole text, never a part: the rest of a secret would
// still help somebody who guesses it.
func redact(text string) string {
	if secretPattern.MatchString(text) || strings.ContainsFunc(text, isUnsafe) {
		return redacted
	}
	return text
}

// redactSource also recognizes a secret that is percent-encoded in the path.
func redactSource(source string) string {
	decoded, err := url.PathUnescape(source)
	if err != nil || redact(decoded) == redacted {
		return redacted
	}
	return redact(source)
}

// isUnsafe covers exactly the characters that the specification names: they
// change what a reader sees, or are not a character at all.
func isUnsafe(character rune) bool {
	return character < 0x20 || character >= 0x7f && character <= 0x9f || character == 0x2028 || character == 0x2029 ||
		character >= 0x202a && character <= 0x202e || character >= 0x2066 && character <= 0x2069 ||
		character == utf8.RuneError
}

// redactPath also replaces a path that a recipient could read differently.
func redactPath(name string) string {
	if strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || slices.Contains(strings.Split(name, "/"), "..") {
		return redacted
	}
	return redact(name)
}
