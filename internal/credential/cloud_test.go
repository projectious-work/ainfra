package credential

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/test/cloudmock"
)

const awsDocument = `main: {provider: aws-sts, region: eu-central-1, jwtFile: /run/jwt, field: accessKeyId,
  roleArn: 'arn:aws:iam::123456789012:role/deployer'}`

func TestAWSProfiles(t *testing.T) {
	t.Parallel()
	for change, accepted := range map[string]bool{
		"":                                      true,
		"duration: 16m":                         true,
		"duration: 15m":                         false, // Not longer than the default minimum.
		"duration: 15m, minimumLifetime: 5m":    true,
		"duration: 12h":                         true,
		"duration: 13h":                         false,
		"duration: 14m, minimumLifetime: 5m":    false,
		"minimumLifetime: 119s":                 false,
		"minimumLifetime: 1h":                   false,
		"sessionName: x":                        false,
		"sessionName: 'with space'":             false,
		"endpoint: 'http://sts.example.com'":    false,
		"endpoint: 'https://sts.example.com/x'": false,
		"endpoint: 'https://vpce.example.com'":  true,
		"caFile: relative.pem":                  false,
		"accessKeyId: AKIAEXAMPLE":              false,
	} {
		text := awsDocument
		if change != "" {
			text = strings.TrimSuffix(text, "}") + ", " + change + "}"
		}
		_, err := ParseProfiles(document(t, text))
		if accepted != (err == nil) {
			t.Errorf("%s: %v", change, err)
		}
		if err != nil && !Has(err, CodeProfile) {
			t.Errorf("%s: wrong code: %v", change, err)
		}
	}
	for arn, endpoint := range map[string]string{
		"arn:aws:iam::123456789012:role/deployer":         "https://sts.eu-central-1.amazonaws.com",
		"arn:aws:iam::123456789012:role/a/b/deployer":     "https://sts.eu-central-1.amazonaws.com",
		"arn:aws-cn:iam::123456789012:role/deployer":      "https://sts.eu-central-1.amazonaws.com.cn",
		"arn:aws:iam::123456789012:role/":                 "",
		"arn:aws:sts::123456789012:assumed-role/x/ainfra": "",
	} {
		profiles, err := ParseProfiles(document(t, strings.Replace(awsDocument,
			"arn:aws:iam::123456789012:role/deployer", arn, 1)))
		if (endpoint == "") != (err != nil) || profiles["main"].AWS.Endpoint != endpoint {
			t.Errorf("%s: %q %v", arn, profiles["main"].AWS.Endpoint, err)
		}
	}
}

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

func TestAWSSessionEndInterruptsTheEngine(t *testing.T) {
	t.Parallel()
	server := cloudmock.New("")
	server.Lifetime = 3 * time.Second
	endpoint := httptest.NewServer(server)
	t.Cleanup(endpoint.Close)
	root := t.TempDir()
	token := filepath.Join(root, "jwt")
	if err := os.WriteFile(token, []byte(cloudmock.Token("job")), 0o600); err != nil {
		t.Fatal(err)
	}
	connected, err := New([]Slot{{Name: "api", Engine: "tofu", Phases: []string{PhaseApply},
		Delivery: Delivery{Environment: "AWS_SESSION_TOKEN"}}}, map[string]string{"api": "main"},
		map[string]Profile{"main": {Provider: ProviderAWSSTS, Field: fieldSessionToken, MinimumLifetime: time.Second,
			Auth: Auth{JWTFile: token}, AWS: AWSRole{Region: "eu-central-1", Endpoint: endpoint.URL,
				RoleARN: cloudmock.RoleARN, SessionName: "ainfra", Duration: time.Hour}}},
		Host{RunsRoot: filepath.Join(root, "runs"), Redactor: &security.Redactor{}, margin: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := connected.Acquire(t.Context(), PhaseApply)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-lease.Context(t.Context()).Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the engine was not interrupted")
	}
	if !Has(lease.Lost(), CodeLost) {
		t.Errorf("lost: %v", lease.Lost())
	}
	if err := lease.Close(); err != nil {
		t.Error(err)
	}
}
