package evidenceexport

import (
	"regexp"
	"slices"
	"strings"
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
	`sk-[A-Za-z0-9_-]{20,}`,
	`hv[bs]\.[A-Za-z0-9_-]{20,}`,
	`AGE-SECRET-KEY-1`,
	`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`,
	`[Bb]earer +[A-Za-z0-9._~+/=-]{8,}`,
	`://[^/@ ]*@`,
}

var secretPattern = regexp.MustCompile(strings.Join(SecretPatterns, "|"))

// redact replaces a whole text, never a part: the rest of a secret would
// still help somebody who guesses it.
func redact(text string) string {
	if secretPattern.MatchString(text) || strings.ContainsFunc(text, isControl) {
		return redacted
	}
	return text
}

// redactPath also replaces a path that a recipient could read differently.
func redactPath(name string) string {
	if strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || slices.Contains(strings.Split(name, "/"), "..") {
		return redacted
	}
	return redact(name)
}
