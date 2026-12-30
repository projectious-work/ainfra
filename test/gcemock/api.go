// Package gcemock simulates the part of the Compute Engine API that the Google
// Cloud template uses, so that its lifecycle runs without a project or cost.
//
// It is a test fixture. State lives in memory, no machine is ever started, and
// a call outside the simulated part answers 501 instead of guessing.
package gcemock

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	maximumBody = 1 << 20
	apiPrefix   = "/compute/v1/projects/"
	// linkPrefix is the address that the real API puts into its links.
	linkPrefix = "https://www.googleapis.com/compute/v1/"
	// TokenPath issues access tokens, like the address in a service account key.
	TokenPath = "/token"
)

// document is a resource in the shape of the API.
type document = map[string]any

// API is one simulated Google Cloud project. It implements http.Handler and is
// safe for concurrent use.
type API struct {
	project string

	mu         sync.Mutex // guards every field below
	nextID     int
	resources  map[string]document // by relative link, such as projects/p/global/networks/n
	operations map[string]*operation
	images     map[string]string // newest image by family
	tokens     []string
	faults     []Fault
	requests   []Request
}

type operation struct {
	link, target, kind, failure string
}

// Request is one API call that the mock answered.
type Request struct {
	Method, Path string
	Status       int
}

// Fault disturbs matching API calls.
type Fault struct {
	Method string
	// Path is a path.Match pattern below the project, such as
	// zones/*/instances.
	Path string
	// Skip lets this many matching calls pass before the fault applies.
	Skip int
	// Times is how many calls to disturb. Zero means one.
	Times int
	// Status answers with this status, Code, and Message without performing the
	// call. Without a status, the call is accepted and its operation fails.
	Status  int
	Code    string
	Message string
}

// apiError is an error in the shape that Google Cloud APIs return.
type apiError struct {
	status          int
	reason, message string
}

func (e *apiError) Error() string { return e.reason + ": " + e.message }

func refuse(status int, reason, format string, arguments ...any) error {
	return &apiError{status, reason, fmt.Sprintf(format, arguments...)}
}

// New creates an empty project. Its operations finish at once, because the
// provider asks only every ten seconds for one that is still running.
func New(project string) *API {
	return &API{
		project: project, nextID: 1000,
		resources: map[string]document{}, operations: map[string]*operation{},
		images: map[string]string{
			"debian-13":       "debian-13-trixie-v20261201",
			"debian-13-arm64": "debian-13-trixie-arm64-v20261201",
		},
	}
}

// Inject queues a fault. When several faults match a call, the first applies.
func (a *API) Inject(fault Fault) {
	fault.Times = max(1, fault.Times)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.faults = append(a.faults, fault)
}

// Requests returns the answered API calls in order.
func (a *API) Requests() []Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.requests)
}

// Resources counts the existing resources by collection, so a clean teardown
// yields an empty map.
func (a *API) Resources() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	counts := map[string]int{}
	for link := range a.resources {
		counts[collectionOf(link)]++
	}
	return counts
}

// Get returns the only resource with this collection and name, or nil.
func (a *API) Get(collection, name string) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	for link, resource := range a.resources {
		if strings.HasSuffix(link, "/"+collection+"/"+name) {
			return resource
		}
	}
	return nil
}

// ServeHTTP answers API calls and requests for an access token.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	status, body := http.StatusOK, any(nil)
	var err error
	if r.URL.Path == TokenPath {
		body, err = a.issueToken(r)
	} else {
		body, err = a.answer(r)
	}
	if err != nil {
		known := &apiError{http.StatusInternalServerError, "backendError", err.Error()}
		errors.As(err, &known)
		status, body = known.status, document{"error": document{
			"code": known.status, "message": known.message,
			"errors": []any{document{"reason": known.reason, "message": known.message, "domain": "global"}},
		}}
	}
	a.requests = append(a.requests, Request{r.Method, r.URL.Path, status})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status is already sent, so a failed write only means the client left.
	_ = json.NewEncoder(w).Encode(body)
}

// issueToken accepts every signed assertion: the signature is not checked.
func (a *API) issueToken(r *http.Request) (any, error) {
	if r.PostFormValue("assertion") == "" {
		return nil, refuse(http.StatusBadRequest, "invalid_grant", "assertion is missing")
	}
	token := fmt.Sprintf("mock-access-token-%d", a.newID())
	a.tokens = append(a.tokens, token)
	return document{"access_token": token, "token_type": "Bearer", "expires_in": 3600}, nil
}

func (a *API) answer(r *http.Request) (any, error) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !slices.Contains(a.tokens, token) {
		return nil, refuse(http.StatusUnauthorized, "authError", "invalid credentials")
	}
	project, call, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, apiPrefix), "/")
	if project != a.project && project != imageProject {
		return nil, refuse(http.StatusForbidden, "forbidden", "no permission for project %q", project)
	}
	if family, found := strings.CutPrefix(call, "global/images/family/"); found {
		return a.image(project, family)
	}
	if name, found := strings.CutPrefix(call, "global/images/"); found {
		return a.image(project, name)
	}
	if project != a.project {
		return nil, refuse(http.StatusForbidden, "forbidden", "no permission for project %q", project)
	}
	fault, failing := a.takeFault(r.Method, call)
	if failing && fault.Status != 0 {
		return nil, refuse(fault.Status, fault.Code, "%s", fault.Message)
	}
	failure := ""
	if failing {
		failure = fault.Code
	}
	return a.dispatch(r, call, failure)
}

// dispatch serves SCOPE/COLLECTION, SCOPE/COLLECTION/NAME, and
// SCOPE/COLLECTION/NAME/ACTION, where SCOPE is global, regions/R, or zones/Z.
func (a *API) dispatch(r *http.Request, call, failure string) (any, error) {
	parts := strings.Split(call, "/")
	scope := 1
	if parts[0] != "global" {
		scope = 2
	}
	link := "projects/" + a.project + "/" + call
	switch rest := parts[min(scope, len(parts)):]; {
	case len(rest) == 0 && r.Method == http.MethodGet && parts[0] == "zones":
		region := parts[1][:max(0, strings.LastIndex(parts[1], "-"))]
		return document{
			"name": parts[1], "status": "UP", "selfLink": linkPrefix + link,
			"region": linkPrefix + "projects/" + a.project + "/regions/" + region,
		}, nil
	case len(rest) >= 2 && rest[0] == "operations":
		return a.poll(strings.TrimSuffix(link, "/wait"))
	case len(rest) == 2 && rest[0] == "machineTypes":
		return document{"name": rest[1], "selfLink": linkPrefix + link}, nil
	case len(rest) == 1 && r.Method == http.MethodPost:
		return a.insert(r, link, failure)
	case len(rest) == 2 && r.Method == http.MethodGet:
		return a.find(link)
	case len(rest) == 2 && r.Method == http.MethodPatch:
		return a.patch(r, link, failure)
	case len(rest) == 2 && r.Method == http.MethodDelete:
		return a.remove(link, failure)
	case len(rest) == 3 && rest[0] == "instances" && rest[2] == "setMetadata" && r.Method == http.MethodPost:
		return a.setMetadata(r, strings.TrimSuffix(link, "/setMetadata"), failure)
	}
	return nil, refuse(http.StatusNotImplemented, "notImplemented", "the mock does not simulate %s %s", r.Method, call)
}

func (a *API) takeFault(method, call string) (Fault, bool) {
	for index := range a.faults {
		fault := &a.faults[index]
		if matched, err := path.Match(fault.Path, call); err != nil || !matched || fault.Method != method {
			continue
		}
		if fault.Skip > 0 {
			fault.Skip--
			continue
		}
		taken := *fault
		if fault.Times--; fault.Times == 0 {
			a.faults = slices.Delete(a.faults, index, index+1)
		}
		return taken, true
	}
	return Fault{}, false
}

// start creates the operation of an accepted change.
func (a *API) start(kind, target, failure string) document {
	parts := strings.Split(target, "/")
	name := "operation-" + strconv.Itoa(a.newID())
	link := strings.Join(parts[:len(parts)-2], "/") + "/operations/" + name
	a.operations[link] = &operation{link, target, kind, failure}
	return a.operations[link].document()
}

func (a *API) poll(link string) (any, error) {
	found, ok := a.operations[link]
	if !ok {
		return nil, notFound(link)
	}
	return found.document(), nil
}

func (o *operation) document() document {
	result := document{
		"kind": "compute#operation", "name": path.Base(o.link), "operationType": o.kind,
		"selfLink": linkPrefix + o.link, "targetLink": linkPrefix + o.target, "status": "DONE",
	}
	if o.failure != "" {
		result["error"] = document{"errors": []any{document{"code": o.failure, "message": "injected fault"}}}
	}
	return result
}

func (a *API) newID() int {
	a.nextID++
	return a.nextID
}

func decode(r *http.Request) (document, error) {
	var body document
	if err := json.NewDecoder(io.LimitReader(r.Body, maximumBody)).Decode(&body); err != nil {
		return nil, refuse(http.StatusBadRequest, "parseError", "invalid JSON body: %v", err)
	}
	return body, nil
}

func notFound(link string) error {
	return refuse(http.StatusNotFound, "notFound", "The resource '%s' was not found", link)
}
