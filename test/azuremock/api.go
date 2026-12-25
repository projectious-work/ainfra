// Package azuremock simulates the part of the Azure Resource Manager API that
// ainfra templates use, so that provider-backed lifecycles run without cost.
//
// It is a test fixture. State lives in memory, no machine is ever started, and
// a resource type outside the simulated part answers 501 with code
// MockUnsupported instead of guessing.
package azuremock

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const maximumBody = 1 << 20

// Options configures a simulated subscription. Every field is required.
type Options struct {
	SubscriptionID string
	TenantID       string
	ClientID       string
	ClientSecret   string
}

// API is one simulated subscription together with the identity service that
// issues its tokens. It is safe for concurrent use.
type API struct {
	options Options
	server  *httptest.Server

	mu         sync.Mutex // guards every field below
	resources  map[string]*resource
	operations map[string]*operation
	faults     []Fault
	requests   []Request
	sequence   int
}

// Request is one API call that the mock answered.
type Request struct {
	Method string
	Path   string
	Status int
}

// operation is a change that the client follows by polling.
type operation struct {
	polled  bool
	failure string // Error code of an operation that ends without success.
}

// Fault makes matching calls fail before they have an effect. With Late set,
// Azure accepts the change instead, and its operation fails afterwards. The
// resource then exists in the state "Failed", and Status is not used.
type Fault struct {
	Late   bool
	Method string
	Path   string // Part of the path, compared without regard to case.
	Skip   int    // Number of matching calls that pass first.
	Times  int    // Number of failing calls.
	Status int
	Code   string
}

// apiError is an error in the shape that Azure Resource Manager returns.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.code + ": " + e.message }

func refuse(status int, code, format string, arguments ...any) error {
	return &apiError{status: status, code: code, message: fmt.Sprintf(format, arguments...)}
}

// NewServer starts an empty simulated subscription. The Azure provider accepts
// only HTTPS, so clients must trust the certificate of the server.
func NewServer(options Options) *API {
	api := &API{options: options, resources: map[string]*resource{}, operations: map[string]*operation{}}
	api.server = httptest.NewTLSServer(http.HandlerFunc(api.serve))
	return api
}

// Close stops the server.
func (a *API) Close() { a.server.Close() }

// Host returns the address for the provider argument metadata_host.
func (a *API) Host() string { return a.server.Listener.Addr().String() }

// Certificate returns the DER certificate that clients must trust.
func (a *API) Certificate() []byte { return a.server.Certificate().Raw }

// Client returns an HTTP client that trusts the server.
func (a *API) Client() *http.Client { return a.server.Client() }

// Inject adds a fault.
func (a *API) Inject(fault Fault) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.faults = append(a.faults, fault)
}

// Requests returns the answered API calls in order.
func (a *API) Requests() []Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Request(nil), a.requests...)
}

// Resources counts the existing resources by type, so a clean teardown yields
// an empty map.
func (a *API) Resources() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	counts := map[string]int{}
	for _, existing := range a.resources {
		counts[existing.kind]++
	}
	return counts
}

// AddDisk adds a disk that no deployment knows, as if somebody else had
// created it in the group.
func (a *API) AddDisk(group, name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := "/subscriptions/" + a.options.SubscriptionID + "/resourceGroups/" + group + "/providers/" + disks + "/" + name
	a.resources[key(id)] = &resource{id: id, name: name, kind: disks, body: map[string]any{"id": id, "name": name}}
}

func (a *API) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	status, body, err := a.answer(w.Header(), r)
	if err != nil {
		var known *apiError
		if !errors.As(err, &known) {
			known = &apiError{status: http.StatusInternalServerError, code: "InternalServerError", message: err.Error()}
		}
		status = known.status
		body = map[string]any{"error": map[string]any{"code": known.code, "message": known.message}}
	}
	a.requests = append(a.requests, Request{Method: r.Method, Path: r.URL.Path, Status: status})
	if body == nil {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status is already sent, so a failed write only means the client left.
	_ = json.NewEncoder(w).Encode(body)
}

func (a *API) answer(header http.Header, r *http.Request) (int, any, error) {
	switch r.URL.Path {
	case "/metadata/endpoints":
		return http.StatusOK, a.metadata(), nil
	case "/" + a.options.TenantID + "/oauth2/v2.0/token":
		return a.issueToken(r)
	}
	if r.Header.Get("Authorization") != "Bearer "+a.token() {
		return 0, nil, refuse(http.StatusUnauthorized, "InvalidAuthenticationToken", "the access token is invalid")
	}
	if r.URL.Query().Get("api-version") == "" {
		return 0, nil, refuse(http.StatusBadRequest, "MissingApiVersionParameter", "the api-version is required")
	}
	fault, found := a.takeFault(r)
	if found && !fault.Late {
		header.Set("Retry-After", "1")
		return 0, nil, refuse(fault.Status, fault.Code, "injected fault")
	}
	if name, found := strings.CutPrefix(r.URL.Path, "/operations/"); found {
		return a.pollOperation(name)
	}
	status, body, err := a.serveResource(header, r)
	if found && err == nil {
		a.failLatestOperation(r.URL.Path, fault.Code)
	}
	return status, body, err
}

// failLatestOperation lets the operation that was just started fail.
func (a *API) failLatestOperation(path, code string) {
	if started := a.operations[a.latestOperation()]; started != nil {
		started.failure = code
	}
	if changed := a.resources[key(path)]; changed != nil {
		changed.properties()["provisioningState"] = "Failed"
	}
}

func (a *API) latestOperation() string { return fmt.Sprintf("%06d", a.sequence) }

// metadata describes this server as a complete Azure cloud.
func (a *API) metadata() any {
	address := a.server.URL
	return map[string]any{
		"name":                     "AzureCloud",
		"portal":                   address,
		"resourceManager":          address,
		"microsoftGraphResourceId": address,
		"graph":                    address,
		"authentication": map[string]any{
			"loginEndpoint":    address,
			"audiences":        []string{address},
			"tenant":           "common",
			"identityProvider": "AAD",
		},
		"suffixes": map[string]any{
			"storage":     "core.mock.invalid",
			"keyVaultDns": "vault.mock.invalid",
		},
	}
}

// token is an unsigned access token. The provider reads its claims.
func (a *API) token() string {
	encode := func(value any) string {
		contents, _ := json.Marshal(value) // Maps of strings always encode.
		return base64.RawURLEncoding.EncodeToString(contents)
	}
	return encode(map[string]string{"alg": "none", "typ": "JWT"}) + "." + encode(map[string]string{
		"tid": a.options.TenantID, "appid": a.options.ClientID, "oid": a.options.ClientID, "idtyp": "app",
	}) + ".mock"
}

func (a *API) issueToken(r *http.Request) (int, any, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, maximumBody)
	if err := r.ParseForm(); err != nil {
		return 0, nil, refuse(http.StatusBadRequest, "invalid_request", "%v", err)
	}
	if r.PostForm.Get("client_id") != a.options.ClientID || r.PostForm.Get("client_secret") != a.options.ClientSecret {
		return http.StatusUnauthorized, map[string]any{
			"error": "invalid_client", "error_description": "AADSTS7000215: Invalid client secret provided.",
		}, nil
	}
	return http.StatusOK, map[string]any{"token_type": "Bearer", "expires_in": 3600, "access_token": a.token()}, nil
}

func (a *API) takeFault(r *http.Request) (Fault, bool) {
	for index := range a.faults {
		fault := &a.faults[index]
		if fault.Times == 0 || fault.Method != r.Method ||
			!strings.Contains(strings.ToLower(r.URL.Path), strings.ToLower(fault.Path)) {
			continue
		}
		if fault.Skip > 0 {
			fault.Skip--
			continue
		}
		fault.Times--
		return *fault, true
	}
	return Fault{}, false
}

// startOperation makes the client poll before it sees the result of a change.
func (a *API) startOperation(header http.Header) {
	a.sequence++
	name := a.latestOperation()
	a.operations[name] = &operation{}
	header.Set("Azure-AsyncOperation", a.server.URL+"/operations/"+name+"?api-version=mock")
	header.Set("Retry-After", "0")
}

func (a *API) pollOperation(name string) (int, any, error) {
	started, found := a.operations[name]
	if !found {
		return 0, nil, refuse(http.StatusNotFound, "NotFound", "operation %s does not exist", name)
	}
	if !started.polled {
		started.polled = true
		return http.StatusOK, map[string]any{"status": "InProgress"}, nil
	}
	if started.failure != "" {
		return http.StatusOK, map[string]any{
			"status": "Failed",
			"error":  map[string]any{"code": started.failure, "message": "injected fault"},
		}, nil
	}
	return http.StatusOK, map[string]any{"status": "Succeeded"}, nil
}

func decode(r *http.Request) (map[string]any, error) {
	body := map[string]any{}
	if err := json.NewDecoder(io.LimitReader(r.Body, maximumBody)).Decode(&body); err != nil {
		return nil, refuse(http.StatusBadRequest, "InvalidRequestContent", "invalid JSON body: %v", err)
	}
	return body, nil
}
