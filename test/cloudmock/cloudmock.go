// Package cloudmock simulates the operations of AWS and Google Cloud that
// credential sources use. It holds everything in memory and is only for tests.
// Paths and fields follow the published API descriptions of both providers.
package cloudmock

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// RoleARN is the only role that the simulated AWS STS knows.
	RoleARN = "arn:aws:iam::123456789012:role/ci/deployer"
	// IdentityProvider is the only workload identity provider.
	IdentityProvider = "//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/test-pool/providers/test-provider"
	// ServiceAccount is the only service account.
	ServiceAccount = "deployer@example-project.iam.gserviceaccount.com"
	// SecretPath is the only secret in the simulated Secret Manager.
	SecretPath = "projects/example-project/secrets/api-token"

	secretResource = "projects/123456789012/secrets/api-token"
	scope          = "https://www.googleapis.com/auth/cloud-platform"
	wrapped        = "wrapped:"
)

// Request is one received request.
type Request struct {
	Operation string
	Status    int
	// Seconds is the lifetime that the request asked for.
	Seconds int
}

// Server is one simulated cloud with all its services on one address.
type Server struct {
	mu       sync.Mutex
	requests []Request
	issued   int
	tokens   map[string]string // access token to principal
	versions []string

	// RoleID changes when somebody deletes and creates the role again.
	RoleID string
	// Lifetime overrides the lifetime of an AWS session.
	Lifetime time.Duration
	// Damaged lets Secret Manager return a wrong checksum.
	Damaged bool
	// Fail returns the status to answer with, or zero to work normally.
	Fail func(operation string) int
}

// New returns a server whose secret has one version.
func New(secret string) *Server {
	return &Server{RoleID: "AROATESTROLE12345678", tokens: map[string]string{}, versions: []string{secret}}
}

// Change runs an update while no request is served.
func (server *Server) Change(update func(*Server)) {
	server.mu.Lock()
	defer server.mu.Unlock()
	update(server)
}

// AddVersion stores the next version of the secret. Call it inside Change.
func (server *Server) AddVersion(secret string) { server.versions = append(server.versions, secret) }

// Requests returns the received requests.
func (server *Server) Requests() []Request {
	server.mu.Lock()
	defer server.mu.Unlock()
	return slices.Clone(server.requests)
}

// Count returns how often an operation succeeded.
func (server *Server) Count(operation string) int {
	count := 0
	for _, request := range server.Requests() {
		if request.Operation == operation && request.Status == http.StatusOK {
			count++
		}
	}
	return count
}

// Token returns an unsigned identity token for a subject.
func Token(subject string) string {
	encode := func(value any) string {
		contents, _ := json.Marshal(value)
		return base64.RawURLEncoding.EncodeToString(contents)
	}
	return encode(map[string]any{"alg": "none"}) + "." +
		encode(map[string]any{"iss": "https://ci.example.com", "sub": subject, "aud": "test-audience"}) + ".c2lnbmF0dXJl"
}

type claims struct {
	Issuer   string `json:"iss"`
	Subject  string `json:"sub"`
	Audience string `json:"aud"`
}

func parse(token string) (claims, bool) {
	var found claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return found, false
	}
	contents, err := base64.RawURLEncoding.DecodeString(parts[1])
	return found, err == nil && json.Unmarshal(contents, &found) == nil && found.Subject != ""
}

// ServeHTTP answers one request.
func (server *Server) ServeHTTP(writer http.ResponseWriter, received *http.Request) {
	server.mu.Lock()
	defer server.mu.Unlock()
	body, _ := io.ReadAll(received.Body)
	request := Request{Operation: operation(received)}
	status, kind, answer := 0, "", ""
	if server.Fail != nil {
		status = server.Fail(request.Operation)
	}
	if status == 0 {
		status, kind, answer = server.answer(received, body, &request)
	}
	request.Status = status
	server.requests = append(server.requests, request)
	if status >= 300 && status < 400 {
		writer.Header().Set("Location", "https://redirect.invalid/")
	}
	writer.Header().Set("Content-Type", kind)
	writer.WriteHeader(status)
	_, _ = io.WriteString(writer, answer) // #nosec G705 -- a test server without browser clients
}

func operation(received *http.Request) string {
	path := received.URL.Path
	switch {
	case received.Header.Get("X-Amz-Target") != "":
		return strings.TrimPrefix(received.Header.Get("X-Amz-Target"), "TrentService.")
	case strings.HasPrefix(path, "/v1/transit/"):
		return "transit-" + strings.Split(path, "/")[3]
	case path == "/v1/token":
		return "exchange"
	case strings.HasSuffix(path, ":generateAccessToken"):
		return "impersonate"
	case strings.HasSuffix(path, ":access"):
		return "access"
	default:
		return "assume"
	}
}

func (server *Server) answer(received *http.Request, body []byte, request *Request) (int, string, string) {
	const jsonType = "application/json"
	var fields map[string]any
	if request.Operation == "assume" {
		return server.assume(received, body, request)
	}
	_ = json.Unmarshal(body, &fields)
	text := func(name string) string { value, _ := fields[name].(string); return value }
	status, answer := http.StatusNotFound, any(nil)
	switch request.Operation {
	case "exchange":
		status, answer = server.exchange(received, text)
	case "impersonate":
		status, answer = server.impersonate(received, fields)
	case "access":
		status, answer = server.access(received)
	case "Encrypt": // AWS KMS
		status, answer = http.StatusOK, map[string]any{"KeyId": text("KeyId"),
			"CiphertextBlob": base64.StdEncoding.EncodeToString([]byte(wrapped + text("Plaintext")))}
	case "Decrypt":
		blob, _ := base64.StdEncoding.DecodeString(text("CiphertextBlob"))
		plain, known := strings.CutPrefix(string(blob), wrapped)
		if !known || !strings.HasPrefix(received.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=") {
			return http.StatusBadRequest, jsonType, `{"__type":"AccessDeniedException"}`
		}
		status, answer = http.StatusOK, map[string]any{"KeyId": text("KeyId"), "Plaintext": plain}
	case "transit-encrypt", "transit-decrypt": // HashiCorp Vault and OpenBao
		if received.Header.Get("X-Vault-Token") != "transit-token" {
			return http.StatusForbidden, jsonType, `{"errors":["permission denied"]}`
		}
		data := map[string]any{"ciphertext": "vault:v1:" + text("plaintext")}
		if request.Operation == "transit-decrypt" {
			data = map[string]any{"plaintext": strings.TrimPrefix(text("ciphertext"), "vault:v1:")}
		}
		status, answer = http.StatusOK, map[string]any{"data": data}
	}
	contents, _ := json.Marshal(answer)
	return status, jsonType, string(contents)
}

func (server *Server) assume(received *http.Request, body []byte, request *Request) (int, string, string) {
	const kind = "text/xml"
	form, err := url.ParseQuery(string(body))
	identity, valid := parse(form.Get("WebIdentityToken"))
	seconds, secondsErr := strconv.Atoi(form.Get("DurationSeconds"))
	session := form.Get("RoleSessionName")
	request.Seconds = seconds
	if err != nil || secondsErr != nil || !valid || received.Method != http.MethodPost || received.URL.Path != "/" ||
		form.Get("Action") != "AssumeRoleWithWebIdentity" || form.Get("Version") != "2011-06-15" ||
		form.Get("RoleArn") != RoleARN || session == "" || seconds < 900 || seconds > 43200 {
		return http.StatusBadRequest, kind, "<ErrorResponse/>"
	}
	server.issued++
	lifetime := time.Duration(seconds) * time.Second
	if server.Lifetime != 0 {
		lifetime = server.Lifetime
	}
	return http.StatusOK, kind, fmt.Sprintf(`<AssumeRoleWithWebIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/">
<AssumeRoleWithWebIdentityResult>
<SubjectFromWebIdentityToken>%s</SubjectFromWebIdentityToken><Audience>%s</Audience>
<AssumedRoleUser><Arn>arn:aws:sts::123456789012:assumed-role/deployer/%s</Arn><AssumedRoleId>%s:%s</AssumedRoleId></AssumedRoleUser>
<Credentials><SessionToken>session-token-%d</SessionToken><SecretAccessKey>secret-access-key-%d</SecretAccessKey>
<Expiration>%s</Expiration><AccessKeyId>ASIATESTKEY%d</AccessKeyId></Credentials>
<Provider>%s</Provider></AssumeRoleWithWebIdentityResult>
<ResponseMetadata><RequestId>test</RequestId></ResponseMetadata></AssumeRoleWithWebIdentityResponse>`,
		identity.Subject, identity.Audience, session, server.RoleID, session, server.issued, server.issued,
		time.Now().Add(lifetime).UTC().Format(time.RFC3339Nano), server.issued, identity.Issuer)
}

func (server *Server) token(principal string) string {
	server.issued++
	token := fmt.Sprintf("google-access-token-%d", server.issued)
	server.tokens[token] = principal
	return token
}

func (server *Server) principal(received *http.Request) string {
	token, _ := strings.CutPrefix(received.Header.Get("Authorization"), "Bearer ")
	return server.tokens[token]
}

func (server *Server) exchange(received *http.Request, text func(string) string) (int, any) {
	identity, valid := parse(text("subjectToken"))
	if !valid || received.Method != http.MethodPost || text("audience") != IdentityProvider || text("scope") != scope ||
		text("grantType") != "urn:ietf:params:oauth:grant-type:token-exchange" ||
		text("requestedTokenType") != "urn:ietf:params:oauth:token-type:access_token" ||
		text("subjectTokenType") != "urn:ietf:params:oauth:token-type:jwt" {
		return http.StatusBadRequest, nil
	}
	// #nosec G101 -- a made-up token
	return http.StatusOK, map[string]any{"access_token": server.token(identity.Subject), "expires_in": 3599,
		"issued_token_type": "urn:ietf:params:oauth:token-type:access_token", "token_type": "Bearer"}
}

func (server *Server) impersonate(received *http.Request, fields map[string]any) (int, any) {
	if server.principal(received) == "" {
		return http.StatusUnauthorized, nil
	}
	if received.URL.Path != "/v1/projects/-/serviceAccounts/"+ServiceAccount+":generateAccessToken" ||
		fmt.Sprint(fields["scope"]) != "["+scope+"]" || fields["lifetime"] != "300s" {
		return http.StatusForbidden, nil
	}
	return http.StatusOK, map[string]any{"accessToken": server.token(ServiceAccount),
		"expireTime": time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339)}
}

func (server *Server) access(received *http.Request) (int, any) {
	if server.principal(received) == "" {
		return http.StatusUnauthorized, nil
	}
	path, _ := strings.CutSuffix(strings.TrimPrefix(received.URL.Path, "/v1/"), ":access")
	version, found := strings.CutPrefix(path, SecretPath+"/versions/")
	number := len(server.versions)
	if version != "latest" {
		number, _ = strconv.Atoi(version)
	}
	if !found || received.Method != http.MethodGet || number < 1 || number > len(server.versions) {
		return http.StatusNotFound, nil
	}
	data := []byte(server.versions[number-1])
	checksum := crc32.Checksum(data, crc32.MakeTable(crc32.Castagnoli))
	if server.Damaged {
		checksum++
	}
	return http.StatusOK, map[string]any{"name": fmt.Sprintf("%s/versions/%d", secretResource, number),
		"payload": map[string]any{"data": base64.StdEncoding.EncodeToString(data),
			"dataCrc32c": strconv.FormatUint(uint64(checksum), 10)}}
}
