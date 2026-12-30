package hcloudmock

import (
	"encoding/json"
	"io"
	"net/http"
	"path"
	"slices"
)

// FaultMode selects how an injected fault disturbs a call.
type FaultMode string

const (
	// FaultError answers with Status and Code without performing the call.
	FaultError FaultMode = "error"
	// FaultFailAction performs the call but lets its action end in an error.
	FaultFailAction FaultMode = "fail-action"
	// FaultDropRequest closes the connection without performing the call.
	FaultDropRequest FaultMode = "drop-request"
	// FaultDropResponse performs the call and then closes the connection, so
	// the client cannot know that the change happened.
	FaultDropResponse FaultMode = "drop-response"
)

// Fault disturbs matching API calls.
type Fault struct {
	Mode FaultMode `json:"mode"`
	// Method is the HTTP method to match. Empty matches every method.
	Method string `json:"method"`
	// Path is a path.Match pattern such as /v1/servers or /v1/servers/*.
	Path string `json:"path"`
	// Skip lets this many matching calls pass before the fault applies.
	Skip int `json:"skip"`
	// Times is how many calls to disturb. Zero means one.
	Times int `json:"times"`
	// Status and Code describe the response of FaultError.
	Status int    `json:"status"`
	Code   string `json:"code"`
}

// Inject queues a fault. When several faults match a call, the first applies.
func (a *API) Inject(fault Fault) error {
	modes := []FaultMode{FaultError, FaultFailAction, FaultDropRequest, FaultDropResponse}
	if !slices.Contains(modes, fault.Mode) {
		return invalid("unknown fault mode %q", fault.Mode)
	}
	if _, err := path.Match(fault.Path, ""); err != nil || fault.Path == "" {
		return invalid("invalid fault path %q", fault.Path)
	}
	if fault.Skip < 0 || fault.Times < 0 {
		return invalid("fault skip and times must not be negative")
	}
	if fault.Mode == FaultError && (fault.Status < 400 || fault.Status > 599 || fault.Code == "") {
		return invalid("an error fault needs a 4xx or 5xx status and a code")
	}
	fault.Times = max(1, fault.Times)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.faults = append(a.faults, fault)
	return nil
}

// takeFault consumes the first fault that applies, or returns the zero Fault.
func (a *API) takeFault(r *http.Request) Fault {
	for index := range a.faults {
		fault := &a.faults[index]
		matched, err := path.Match(fault.Path, r.URL.Path)
		if err != nil || !matched || fault.Method != "" && fault.Method != r.Method {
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
		return taken
	}
	return Fault{}
}

// registerControl adds the unauthenticated control calls for external scripts.
func (a *API) registerControl() {
	a.mux.HandleFunc("GET /_mock/resources", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, a.Resources())
	})
	a.mux.HandleFunc("GET /_mock/requests", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, append([]Request{}, a.Requests()...))
	})
	a.mux.HandleFunc("POST /_mock/reset", func(w http.ResponseWriter, _ *http.Request) {
		a.Reset()
		writeJSON(w, http.StatusNoContent, nil)
	})
	a.mux.HandleFunc("POST /_mock/faults", func(w http.ResponseWriter, r *http.Request) {
		var fault Fault
		decoder := json.NewDecoder(io.LimitReader(r.Body, maximumBody))
		decoder.DisallowUnknownFields()
		err := decoder.Decode(&fault)
		if err != nil {
			err = invalid("invalid fault: %v", err)
		} else {
			err = a.Inject(fault)
		}
		if err != nil {
			status, body := errorResponse(err)
			writeJSON(w, status, body)
			return
		}
		writeJSON(w, http.StatusNoContent, nil)
	})
}
