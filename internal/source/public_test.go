package source

import "testing"

func TestPublicSourceHasNoPathOrCredential(t *testing.T) {
	t.Parallel()
	for recorded, want := range map[string]string{
		"local:../private/template":                                        "local",
		"git::https://git.example.com/a/b.git//cluster":                    "git::https://git.example.com/a/b.git//cluster",
		"git::https://user:s3cret@git.example.com/a/b.git//cluster":        "git::https://git.example.com/a/b.git//cluster",
		"git::ssh://git@git.example.com/a/b.git":                           "git::ssh://git.example.com/a/b.git",
		"git::https://git.example.com/a/b.git?access_token=s3cret&depth=1": "git::https://git.example.com/a/b.git?access_token=redacted&depth=1",
	} {
		if got, err := Public(recorded); err != nil || got != want {
			t.Errorf("%s: %q %v", recorded, got, err)
		}
	}
	if got, err := Public("file:///home/operator"); err == nil {
		t.Errorf("an unknown source was accepted: %q", got)
	}
}
