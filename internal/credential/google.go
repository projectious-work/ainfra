package credential

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/projectious-work/ainfra/internal/security"
)

const (
	googleScope       = "https://www.googleapis.com/auth/cloud-platform"
	latestVersion     = "latest"
	impersonationTime = "300s"
)

var (
	projectPattern        = regexp.MustCompile(`^([a-z][a-z0-9-]{4,28}[a-z0-9]|[1-9][0-9]*)$`)
	secretPattern         = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)
	secretVersionPattern  = regexp.MustCompile(`^(latest|[1-9][0-9]*)$`)
	identityPoolPattern   = regexp.MustCompile(`^//iam\.googleapis\.com/projects/[1-9][0-9]*/locations/global/workloadIdentityPools/[a-z0-9-]{4,32}/providers/[a-z0-9-]{4,32}$`)
	serviceAccountPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*@[a-z0-9.-]+\.gserviceaccount\.com$`)
	secretNamePattern     = regexp.MustCompile(`^projects/([^/]+)/secrets/([^/]+)/versions/([1-9][0-9]*)$`)
)

// GoogleEndpoints are the addresses of the three services that ainfra uses.
type GoogleEndpoints struct {
	STS            string `yaml:"sts"`
	IAMCredentials string `yaml:"iamCredentials"`
	SecretManager  string `yaml:"secretManager"`
}

// GoogleSecret selects a secret and the identity that reads it.
type GoogleSecret struct {
	Project, Secret, Version         string
	IdentityProvider, ServiceAccount string
	Endpoints                        GoogleEndpoints
}

func parseGoogleProfile(node *yaml.Node) (Profile, error) {
	var value struct {
		Provider         string    `yaml:"provider"`
		Project          string    `yaml:"project"`
		Secret           string    `yaml:"secret"`
		Version          string    `yaml:"version"`
		IdentityProvider string    `yaml:"identityProvider"`
		JWTFile          string    `yaml:"jwtFile"`
		ServiceAccount   string    `yaml:"serviceAccount"`
		Endpoints        yaml.Node `yaml:"endpoints"`
		CAFile           string    `yaml:"caFile"`
		AllowRotation    bool      `yaml:"allowRotation"`
	}
	if err := strict(node, &value); err != nil {
		return Profile{}, err
	}
	present := mapping(node)
	// #nosec G101 -- public service addresses
	secret := GoogleSecret{Project: value.Project, Secret: value.Secret, Version: latestVersion,
		IdentityProvider: value.IdentityProvider, ServiceAccount: value.ServiceAccount,
		Endpoints: GoogleEndpoints{STS: "https://sts.googleapis.com",
			IAMCredentials: "https://iamcredentials.googleapis.com",
			SecretManager:  "https://secretmanager.googleapis.com"}}
	if present["version"] {
		secret.Version = value.Version
	}
	if present["endpoints"] {
		if value.Endpoints.Kind != yaml.MappingNode || strict(&value.Endpoints, &secret.Endpoints) != nil {
			return Profile{}, errors.New("endpoints is invalid")
		}
	}
	for field, address := range map[string]string{"endpoints.sts": secret.Endpoints.STS,
		"endpoints.iamCredentials": secret.Endpoints.IAMCredentials,
		"endpoints.secretManager":  secret.Endpoints.SecretManager} {
		if err := checkAddress(field, address); err != nil {
			return Profile{}, err
		}
	}
	switch {
	case !projectPattern.MatchString(value.Project):
		return Profile{}, errors.New("project is not a project ID or number")
	case !secretPattern.MatchString(value.Secret):
		return Profile{}, errors.New("secret is not the name of a secret")
	case !secretVersionPattern.MatchString(secret.Version):
		return Profile{}, errors.New("version must be latest or a number")
	case !identityPoolPattern.MatchString(value.IdentityProvider):
		return Profile{}, errors.New("identityProvider is not the resource name of a workload identity pool provider")
	case present["serviceAccount"] && !serviceAccountPattern.MatchString(value.ServiceAccount):
		return Profile{}, errors.New("serviceAccount is not the address of a service account")
	case !absolute(value.JWTFile):
		return Profile{}, errors.New("jwtFile must be an absolute path")
	case present["caFile"] && !absolute(value.CAFile):
		return Profile{}, errors.New("caFile must be an absolute path")
	case value.AllowRotation && secret.Version != latestVersion:
		return Profile{}, errors.New("allowRotation applies only to the version latest")
	}
	return Profile{Provider: value.Provider, CAFile: value.CAFile, Auth: Auth{JWTFile: value.JWTFile},
		AllowRotation: value.AllowRotation, Google: secret}, nil
}

// googleSession is one read of a secret. The access tokens cannot be revoked.
// They stay in memory and end by themselves.
type googleSession struct {
	client          *http.Client
	secret          GoogleSecret
	issuer, subject string
	resource        string
	version, value  string
}

func openGoogle(ctx context.Context, name string, profile Profile, redactor *security.Redactor) (*googleSession, error) {
	session := &googleSession{secret: profile.Google}
	client, err := baoClient(profile)
	if err != nil {
		return session, fileFailure(name, err)
	}
	session.client = client
	token, err := readIdentityToken(profile.Auth.JWTFile, redactor)
	if err != nil {
		return session, fileFailure(name, err)
	}
	access, err := session.exchange(ctx, token, redactor)
	if err == nil && profile.Google.ServiceAccount != "" {
		access, err = session.impersonate(ctx, access, redactor)
	}
	if err == nil {
		err = session.read(ctx, access)
	}
	if err != nil {
		return session, acquisition(name, err)
	}
	return session, nil
}

// exchange trades the identity token for a Google access token.
func (session *googleSession) exchange(ctx context.Context, token string, redactor *security.Redactor) (string, error) {
	var answer struct {
		AccessToken string `json:"access_token"`
	}
	// #nosec G101 -- names of token types, no token
	if err := session.call(ctx, session.secret.Endpoints.STS+"/v1/token", "", map[string]any{
		"grantType":          "urn:ietf:params:oauth:grant-type:token-exchange",
		"requestedTokenType": "urn:ietf:params:oauth:token-type:access_token",
		"subjectTokenType":   "urn:ietf:params:oauth:token-type:jwt",
		"audience":           session.secret.IdentityProvider, "scope": googleScope, "subjectToken": token,
	}, &answer); err != nil {
		return "", fmt.Errorf("the login failed: %w", err)
	}
	redactor.Add(answer.AccessToken)
	if !headerSafe(answer.AccessToken) {
		return "", errors.New("the login returned no usable token")
	}
	// Google verified this exact token, so its claims name the caller.
	issuer, subject, err := identityClaims(token)
	session.issuer, session.subject = issuer, subject
	return answer.AccessToken, err
}

// identityClaims reads issuer and subject of a token that the provider has
// already verified. Never use it to trust a token.
func identityClaims(token string) (string, string, error) {
	invalid := errors.New("the JWT names no issuer and subject")
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", "", invalid
	}
	contents, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Issuer  string `json:"iss"`
		Subject string `json:"sub"`
	}
	if err != nil || json.Unmarshal(contents, &claims) != nil || claims.Issuer == "" || claims.Subject == "" {
		return "", "", invalid
	}
	return claims.Issuer, claims.Subject, nil
}

func (session *googleSession) impersonate(ctx context.Context, access string, redactor *security.Redactor) (string, error) {
	var answer struct {
		AccessToken string `json:"accessToken"`
	}
	if err := session.call(ctx, session.secret.Endpoints.IAMCredentials+"/v1/projects/-/serviceAccounts/"+
		session.secret.ServiceAccount+":generateAccessToken", access,
		map[string]any{"scope": []string{googleScope}, "lifetime": impersonationTime}, &answer); err != nil {
		return "", fmt.Errorf("the service account could not be used: %w", err)
	}
	redactor.Add(answer.AccessToken)
	if !headerSafe(answer.AccessToken) {
		return "", errors.New("the service account returned no usable token")
	}
	return answer.AccessToken, nil
}

func (session *googleSession) read(ctx context.Context, access string) error {
	var answer struct {
		Name    string `json:"name"`
		Payload struct {
			Data     []byte `json:"data"`
			Checksum string `json:"dataCrc32c"`
		} `json:"payload"`
	}
	secret := session.secret
	if err := session.call(ctx, fmt.Sprintf("%s/v1/projects/%s/secrets/%s/versions/%s:access",
		secret.Endpoints.SecretManager, secret.Project, secret.Secret, secret.Version), access, nil, &answer); err != nil {
		return fmt.Errorf("the secret could not be read: %w", err)
	}
	defer clear(answer.Payload.Data)
	// The answer names the project by its number.
	name := secretNamePattern.FindStringSubmatch(answer.Name)
	if name == nil || name[2] != secret.Secret ||
		secret.Version != latestVersion && name[3] != secret.Version {
		return errors.New("the answer does not describe the requested secret")
	}
	checksum := crc32.Checksum(answer.Payload.Data, crc32.MakeTable(crc32.Castagnoli))
	if answer.Payload.Checksum != strconv.FormatUint(uint64(checksum), 10) {
		return errors.New("the secret was damaged during the transfer")
	}
	if !utf8.Valid(answer.Payload.Data) {
		return errors.New("the secret is not text")
	}
	session.resource = "projects/" + name[1] + "/secrets/" + name[2]
	session.version, session.value = name[3], string(answer.Payload.Data)
	return nil
}

// call sends JSON, or reads when there is no body.
func (session *googleSession) call(ctx context.Context, address, access string, body, answer any) error {
	request := webRequest{method: http.MethodGet, url: address, header: map[string]string{}}
	if access != "" {
		request.header["Authorization"] = "Bearer " + access
	}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return errors.New("the request cannot be encoded")
		}
		request.method, request.body = http.MethodPost, string(encoded)
		request.header["Content-Type"] = "application/json"
	}
	contents, err := send(ctx, session.client, request)
	if err != nil {
		return err
	}
	defer clear(contents)
	if json.Unmarshal(contents, answer) != nil {
		return errors.New("the answer is not valid")
	}
	return nil
}

func (session *googleSession) found(Profile) (source, error) {
	return source{value: session.value, version: session.version, authority: map[string]any{
		"endpoints": map[string]any{"sts": session.secret.Endpoints.STS,
			"iamCredentials": session.secret.Endpoints.IAMCredentials,
			"secretManager":  session.secret.Endpoints.SecretManager},
		"identityProvider": session.secret.IdentityProvider, "issuer": session.issuer, "subject": session.subject,
		"serviceAccount": session.secret.ServiceAccount, "secret": session.resource,
		"requestedVersion": session.secret.Version}}, nil
}

func (session *googleSession) remaining() time.Duration { return 0 }

func (session *googleSession) refresh(context.Context) error { return nil }

func (session *googleSession) close(context.Context) error {
	if session.client != nil {
		session.client.CloseIdleConnections()
	}
	return nil
}
