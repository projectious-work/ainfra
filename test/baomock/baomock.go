// Package baomock simulates the OpenBao operations that ainfra uses. It holds
// everything in memory and is only for tests.
package baomock

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Token is one OpenBao token.
type Token struct {
	EntityID         string
	Policies         []string
	IdentityPolicies []string
	TTL              time.Duration // zero means no expiry
	Renewable        bool
}

// Dynamic describes the leases that a dynamic secret path issues.
type Dynamic struct {
	TTL time.Duration
	// RenewTTL is the lifetime after a renewal; zero refuses to renew.
	RenewTTL time.Duration
}

// Request is one received request.
type Request struct {
	Method, Path, Token string
	Status              int
}

// Server is one simulated OpenBao.
type Server struct {
	mu       sync.Mutex
	tokens   map[string]*Token
	secrets  map[string]map[string]any
	versions map[string]int
	dynamic  map[string]Dynamic
	leases   map[string]string // lease to path
	requests []Request
	issued   int
	// Login is the token that a JWT login issues.
	Login Token
	// Batch lets a login issue a batch token.
	Batch bool
	// Fail returns the status to answer with, or zero to work normally.
	Fail func(Request) int
}

// New returns a server that knows the given static tokens.
func New(tokens map[string]Token) *Server {
	server := &Server{tokens: map[string]*Token{}, secrets: map[string]map[string]any{},
		versions: map[string]int{}, dynamic: map[string]Dynamic{}, leases: map[string]string{},
		Login: Token{EntityID: "entity-1", Policies: []string{"default"},
			IdentityPolicies: []string{"deployer"}, TTL: time.Hour, Renewable: true}}
	for name, token := range tokens {
		server.tokens[name] = &token
	}
	return server
}

// Change runs an update while no request is served.
func (server *Server) Change(update func(*Server)) {
	server.mu.Lock()
	defer server.mu.Unlock()
	update(server)
}

// SetToken replaces one token. Call it inside Change.
func (server *Server) SetToken(name string, token Token) { server.tokens[name] = &token }

// PutKV stores the next version of a KV secret. Call it inside Change.
func (server *Server) PutKV(mount, path string, fields map[string]any) {
	key := mount + "/data/" + path
	server.secrets[key] = fields
	server.versions[key]++
}

// PutDynamic defines a path that issues credentials with leases. Call it
// inside Change.
func (server *Server) PutDynamic(path string, dynamic Dynamic) { server.dynamic[path] = dynamic }

// Requests returns the received requests.
func (server *Server) Requests() []Request {
	server.mu.Lock()
	defer server.mu.Unlock()
	return slices.Clone(server.requests)
}

// Count returns how many requests a path received successfully.
func (server *Server) Count(path string) int {
	count := 0
	for _, request := range server.Requests() {
		if request.Path == path && request.Status < 300 {
			count++
		}
	}
	return count
}

// Leases returns the number of leases that are still valid.
func (server *Server) Leases() int {
	server.mu.Lock()
	defer server.mu.Unlock()
	return len(server.leases)
}

// Tokens returns the names of all valid tokens.
func (server *Server) Tokens() []string {
	server.mu.Lock()
	defer server.mu.Unlock()
	return slices.Sorted(maps.Keys(server.tokens))
}

// ServeHTTP answers one request.
func (server *Server) ServeHTTP(writer http.ResponseWriter, received *http.Request) {
	server.mu.Lock()
	defer server.mu.Unlock()
	request := Request{Method: received.Method, Path: strings.TrimPrefix(received.URL.Path, "/v1/"),
		Token: received.Header.Get("X-Vault-Token")}
	var body map[string]any
	_ = json.NewDecoder(received.Body).Decode(&body)
	status, response := 0, any(nil)
	if server.Fail != nil {
		status = server.Fail(request)
	}
	if status == 0 {
		status, response = server.answer(request, body)
	}
	request.Status = status
	server.requests = append(server.requests, request)
	if status >= 300 && status < 400 {
		writer.Header().Set("Location", "https://redirect.invalid/")
	}
	if status == http.StatusOK {
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(response)
		return
	}
	writer.WriteHeader(status)
}

func (server *Server) answer(request Request, body map[string]any) (int, any) {
	route := request.Method + " " + request.Path
	if route == "POST auth/jwt/login" {
		return server.login(body)
	}
	token, known := server.tokens[request.Token]
	if !known {
		return http.StatusForbidden, nil
	}
	lease, _ := body["lease_id"].(string)
	switch route {
	case "GET auth/token/lookup-self":
		return http.StatusOK, map[string]any{"data": map[string]any{"entity_id": token.EntityID,
			"policies": token.Policies, "identity_policies": token.IdentityPolicies,
			"ttl": seconds(token.TTL), "renewable": token.Renewable}}
	case "POST auth/token/renew-self":
		return http.StatusOK, map[string]any{"auth": map[string]any{"lease_duration": seconds(token.TTL)}}
	case "POST auth/token/revoke-self":
		delete(server.tokens, request.Token)
		maps.DeleteFunc(server.leases, func(lease, _ string) bool { return strings.HasPrefix(lease, request.Token+"/") })
		return http.StatusNoContent, nil
	case "POST sys/leases/renew":
		dynamic := server.dynamic[server.leases[lease]]
		if dynamic.RenewTTL == 0 {
			return http.StatusBadRequest, nil
		}
		return http.StatusOK, map[string]any{"lease_id": lease, "lease_duration": seconds(dynamic.RenewTTL)}
	case "POST sys/leases/revoke":
		if _, exists := server.leases[lease]; !exists || body["sync"] != true {
			return http.StatusBadRequest, nil
		}
		delete(server.leases, lease)
		return http.StatusNoContent, nil
	}
	if fields, exists := server.secrets[request.Path]; exists && request.Method == http.MethodGet {
		return http.StatusOK, map[string]any{"data": map[string]any{"data": fields,
			"metadata": map[string]any{"version": server.versions[request.Path]}}}
	}
	if dynamic, exists := server.dynamic[request.Path]; exists && request.Method == http.MethodGet {
		server.issued++
		lease := fmt.Sprintf("%s/%s/%d", request.Token, request.Path, server.issued)
		server.leases[lease] = request.Path
		return http.StatusOK, map[string]any{"lease_id": lease, "lease_duration": seconds(dynamic.TTL),
			"renewable": dynamic.RenewTTL > 0, "data": map[string]any{
				"username": fmt.Sprintf("dynamic-user-%d", server.issued),
				"password": fmt.Sprintf("dynamic-password-%d", server.issued)}}
	}
	return http.StatusNotFound, nil
}

func (server *Server) login(body map[string]any) (int, any) {
	if body["role"] == nil || body["jwt"] == nil {
		return http.StatusBadRequest, nil
	}
	server.issued++
	name, kind := fmt.Sprintf("issued-token-%d", server.issued), "service"
	if server.Batch {
		kind = "batch"
	}
	token := server.Login
	server.tokens[name] = &token
	return http.StatusOK, map[string]any{"auth": map[string]any{"client_token": name, "token_type": kind,
		"lease_duration": seconds(token.TTL), "renewable": token.Renewable}}
}

func seconds(duration time.Duration) int { return int(duration / time.Second) }
