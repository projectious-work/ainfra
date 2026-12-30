package credential

import (
	"testing"

	"github.com/projectious-work/ainfra/test/cloudmock"
)

func TestGoogleProfiles(t *testing.T) {
	t.Parallel()
	valid := "main: {provider: google-secret-manager, project: example-project, secret: api-token, jwtFile: /run/jwt, " +
		"identityProvider: '" + cloudmock.IdentityProvider + "'"
	for change, accepted := range map[string]bool{
		"":                                     true,
		"version: latest, allowRotation: true": true,
		"version: '3'":                         true,
		"version: 3":                           true,
		"version: '0'":                         false,
		"version: '3', allowRotation: true":    false,
		"serviceAccount: someone@example.com":  false,
		"serviceAccount: " + cloudmock.ServiceAccount: true,
		"endpoints: {sts: 'https://sts.example.com'}": true,
		"endpoints: {sts: 'http://sts.example.com'}":  false,
		"endpoints: {other: 'https://example.com'}":   false,
		"endpoints: 'https://example.com'":            false,
	} {
		text := valid
		if change != "" {
			text += ", " + change
		}
		_, err := ParseProfiles(document(t, text+"}"))
		if accepted != (err == nil) {
			t.Errorf("%s: %v", change, err)
		}
	}
}
