package evidenceexport

import (
	"strings"
	"testing"
)

func TestRedactReplacesTheWholeText(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a1", 12)
	for _, secret := range []string{
		"-----BEGIN " + "PRIVATE KEY-----", "AKIA" + strings.Repeat("A", 16), "ghp_" + long, "github_pat_" + long,
		"glpat-" + long, "xoxb-" + long, "sk-" + long, "hvs." + long, "hvr." + long, "s." + long, "AGE-SECRET-KEY-1" + long,
		"eyJ" + long + "." + long + "." + long, "Bearer " + long, "https://user:password@example.com", "line\nbreak", "\x7f", "\u0085", "\u202e", "\ufffd",
	} {
		if got := redact("before " + secret + " after"); got != redacted {
			t.Errorf("%q became %q", secret, got)
		}
	}
	for _, text := range []string{"deployment-agent", "disk-encryption-configuration-main", "1.10.6", "git::https://git.example.com/a/b.git//cluster", "Jörg"} {
		if got := redact(text); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
	for path, want := range map[string]string{"inputs/main.tfvars": "inputs/main.tfvars", "/etc/x": redacted,
		"a/../b": redacted, `a\b`: redacted, "a..b": "a..b"} {
		if got := redactPath(path); got != want {
			t.Errorf("path %q became %q", path, got)
		}
	}
	if redactSource("git::https://git.example.com/ghp%5F"+long) != redacted ||
		redactSource("git::https://git.example.com/a%20b.git") == redacted {
		t.Error("an encoded source is judged wrongly")
	}
	if ValidRunID("backup-customer-10.1.2.3-old") || !ValidRunID("20261201T090000Z-0123456789abcdef0123456789abcdef") {
		t.Error("a run ID is judged wrongly")
	}
}
