// Package hcloudmock simulates the part of the Hetzner Cloud API that ainfra
// templates use, so that provider-backed lifecycles run without cost.
//
// It is a test fixture. State lives in memory, no machine is ever started, and
// an endpoint outside the simulated part answers 501 with code
// mock_unsupported instead of guessing.
package hcloudmock

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maximumBody  = 1 << 20
	requestQuota = 3600
)

// Options configures a simulated project.
type Options struct {
	// Token is the only accepted bearer token. When empty, every non-empty
	// bearer token is accepted.
	Token string
	// ActionPolls is how often an action is reported as running before it
	// finishes. Zero finishes every action immediately.
	ActionPolls int
	// Now supplies timestamps and defaults to time.Now.
	Now func() time.Time
}

// API is one simulated Hetzner Cloud project. It implements http.Handler and
// is safe for concurrent use.
type API struct {
	options Options
	mux     *http.ServeMux

	mu       sync.Mutex // guards every field below
	nextID   int64
	project  project
	faults   []Fault
	requests []Request
}

// project holds the resources that a reset discards.
type project struct {
	actions         []*action
	firewalls       []*firewall
	networks        []*network
	placementGroups []*placementGroup
	servers         []*server
	sshKeys         []*sshKey
}

// Request is one API call that the mock answered.
type Request struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

// apiError is an error in the shape that the Hetzner Cloud API returns.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.code + ": " + e.message }

func refuse(status int, code, format string, arguments ...any) error {
	return &apiError{status: status, code: code, message: fmt.Sprintf(format, arguments...)}
}

func invalid(format string, arguments ...any) error {
	return refuse(http.StatusUnprocessableEntity, "invalid_input", format, arguments...)
}

func notFound(kind string, id int64) error {
	return refuse(http.StatusNotFound, "not_found", "%s with ID '%d' not found", kind, id)
}

// call is one authenticated request whose handler runs under the API lock.
type call struct {
	*http.Request
	failAction bool
}

type endpoint func(*call) (status int, body any, err error)

// New creates an empty simulated project.
func New(options Options) *API {
	if options.Now == nil {
		options.Now = time.Now
	}
	api := &API{options: options, mux: http.NewServeMux(), nextID: 1000}
	api.registerCatalog()
	api.registerActions()
	api.registerSSHKeys()
	api.registerPlacementGroups()
	api.registerNetworks()
	api.registerFirewalls()
	api.registerServers()
	api.registerControl()
	api.handle("/", func(c *call) (int, any, error) {
		return 0, nil, refuse(http.StatusNotImplemented, "mock_unsupported",
			"the mock does not simulate %s %s", c.Method, c.URL.Path)
	})
	return api
}

// ServeHTTP answers API calls below /v1 and control calls below /_mock.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.mux.ServeHTTP(w, r) }

// Requests returns the answered API calls in order.
func (a *API) Requests() []Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Request(nil), a.requests...)
}

// Reset discards every resource, pending fault, and recorded request.
func (a *API) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.project, a.faults, a.requests = project{}, nil, nil
}

// Resources counts the existing resources by collection. Empty collections are
// omitted, so a clean teardown yields an empty map.
func (a *API) Resources() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	counts := map[string]int{
		"firewalls":        len(a.project.firewalls),
		"networks":         len(a.project.networks),
		"placement_groups": len(a.project.placementGroups),
		"servers":          len(a.project.servers),
		"ssh_keys":         len(a.project.sshKeys),
	}
	for name, count := range counts {
		if count == 0 {
			delete(counts, name)
		}
	}
	return counts
}

func (a *API) handle(pattern string, serve endpoint) {
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		status, body, dropped := a.answer(r, serve)
		if dropped {
			// Aborting the handler closes the connection without a response.
			panic(http.ErrAbortHandler)
		}
		writeJSON(w, status, body)
	})
}

// answer runs one API call, including authentication and injected faults.
func (a *API) answer(r *http.Request, serve endpoint) (status int, body any, dropped bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		a.requests = append(a.requests, Request{Method: r.Method, Path: r.URL.Path, Status: status})
	}()

	if err := a.authenticate(r); err != nil {
		status, body = errorResponse(err)
		return status, body, false
	}
	fault := a.takeFault(r)
	switch fault.Mode {
	case FaultError:
		status, body = errorResponse(refuse(fault.Status, fault.Code, "injected fault"))
		return status, body, false
	case FaultDropRequest:
		return 0, nil, true
	}
	status, body, err := serve(&call{Request: r, failAction: fault.Mode == FaultFailAction})
	if err != nil {
		status, body = errorResponse(err)
	}
	return status, body, fault.Mode == FaultDropResponse
}

func (a *API) authenticate(r *http.Request) error {
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found || token == "" || a.options.Token != "" && token != a.options.Token {
		return refuse(http.StatusUnauthorized, "unauthorized", "unable to authenticate")
	}
	return nil
}

func errorResponse(err error) (int, any) {
	var known *apiError
	if !errors.As(err, &known) {
		known = &apiError{status: http.StatusInternalServerError, code: "server_error", message: err.Error()}
	}
	return known.status, map[string]any{"error": map[string]any{
		"code": known.code, "message": known.message, "details": nil,
	}}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("RateLimit-Limit", strconv.Itoa(requestQuota))
	w.Header().Set("RateLimit-Remaining", strconv.Itoa(requestQuota-1))
	w.Header().Set("RateLimit-Reset", strconv.FormatInt(time.Now().Unix()+1, 10))
	if body == nil {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status is already sent, so a failed write only means the client left.
	_ = json.NewEncoder(w).Encode(body)
}

// decode reads the JSON body of a call. An absent body leaves target unchanged.
func decode(c *call, target any) error {
	err := json.NewDecoder(io.LimitReader(c.Body, maximumBody)).Decode(target)
	if err != nil && !errors.Is(err, io.EOF) {
		return refuse(http.StatusBadRequest, "json_error", "invalid JSON body: %v", err)
	}
	return nil
}

func pathID(c *call) (int64, error) {
	id, err := strconv.ParseInt(c.PathValue("id"), 10, 64)
	if err != nil {
		return 0, invalid("invalid ID %q", c.PathValue("id"))
	}
	return id, nil
}

func (a *API) newID() int64 {
	a.nextID++
	return a.nextID
}
