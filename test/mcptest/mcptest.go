// Package mcptest drives a compiled ainfra MCP server as an external client
// and signs approvals as an independent operator.
package mcptest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	caller = "agent-1"
	issuer = "operator-1"
)

// Client is one connected MCP session.
type Client struct {
	Session *mcp.ClientSession

	t   *testing.T
	ctx context.Context
}

// Connect starts the server process and closes the session with the test.
func Connect(t *testing.T, ctx context.Context, server *exec.Cmd) Client {
	t.Helper()
	stderr := &strings.Builder{}
	server.Stderr = stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "ainfra-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: server}, nil)
	if err != nil {
		t.Fatalf("connect: %v, stderr: %s", err, stderr)
	}
	t.Cleanup(func() { _ = session.Close() })
	return Client{Session: session, t: t, ctx: ctx}
}

// Call decodes the tool result and reports whether the tool succeeded.
func (client Client) Call(name string, arguments, result any) bool {
	client.t.Helper()
	response, err := client.Session.CallTool(client.ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		client.t.Fatalf("%s: %v", name, err)
	}
	contents, err := json.Marshal(response.StructuredContent)
	if err != nil {
		client.t.Fatal(err)
	}
	envelope := struct {
		OK     bool `json:"ok"`
		Result any  `json:"result"`
	}{Result: result}
	if err := json.Unmarshal(contents, &envelope); err != nil {
		client.t.Fatalf("%s: %v in %s", name, err, contents)
	}
	if envelope.OK == response.IsError {
		client.t.Fatalf("%s: inconsistent result %s", name, contents)
	}
	if !envelope.OK {
		client.t.Logf("%s refused: %s", name, contents)
	}
	return envelope.OK
}

// Refuse requires that a tool fails with the given diagnostic code.
func (client Client) Refuse(name string, arguments any, code string) {
	client.t.Helper()
	result, err := client.Session.CallTool(client.ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		client.t.Fatalf("%s: %v", name, err)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		client.t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"code":"`+code+`"`) {
		client.t.Fatalf("%s: want %s, got %s", name, code, encoded)
	}
}

// Must fails the test unless the tool succeeds.
func (client Client) Must(name string, arguments, result any) {
	client.t.Helper()
	if !client.Call(name, arguments, result) {
		client.t.Fatalf("%s failed", name)
	}
}

// Identity is the part of a plan result that an approval binds.
type Identity struct {
	PlanID     string `json:"planId"`
	RunID      string `json:"runId"`
	PlanDigest string `json:"planDigest"`
}

// Grant is the signed content of one approval.
type Grant struct {
	AuthorizationID string `json:"authorizationId"`
	Issuer          string `json:"issuer"`
	Caller          string `json:"caller"`
	ProjectRoot     string `json:"projectRoot"`
	Operation       string `json:"operation"`
	PlanID          string `json:"planId"`
	PlanDigest      string `json:"planDigest"`
	Intent          string `json:"intent"`
	ApprovedAt      string `json:"approvedAt"`
	ExpiresAt       string `json:"expiresAt"`
}

// Sign returns the approval that an operator hands to the agent.
func Sign(t *testing.T, privateKey ed25519.PrivateKey, grant Grant) string {
	t.Helper()
	payload, err := json.Marshal(grant)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(privateKey, append([]byte("ainfra-mcp-authorization-v1\n"), payload...))
	approval, err := json.Marshal(map[string]any{"schemaVersion": 1,
		"grant": json.RawMessage(payload), "signature": base64.StdEncoding.EncodeToString(signature)})
	if err != nil {
		t.Fatal(err)
	}
	return string(approval)
}

// Approver holds an operator key outside the agent's reach.
type Approver struct {
	// TrustPath is the trust store to pass as --authorization-trust.
	TrustPath string

	t          *testing.T
	privateKey ed25519.PrivateKey
}

// NewApprover creates a key and the trust store that names it.
func NewApprover(t *testing.T) Approver {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := json.Marshal(map[string]any{"schemaVersion": 1, "issuers": []any{map[string]any{
		"id": issuer, "publicKey": base64.StdEncoding.EncodeToString(publicKey)}}})
	if err != nil {
		t.Fatal(err)
	}
	trustPath := filepath.Join(t.TempDir(), "trust.json")
	if err := os.WriteFile(trustPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	return Approver{TrustPath: trustPath, t: t, privateKey: privateKey}
}

// Approve returns the arguments of one approved operation on root. The
// operation is also the intent, except that configure and deploy use an apply
// plan.
func (approver Approver) Approve(root, operation, planID, planDigest string) map[string]any {
	approver.t.Helper()
	intent := operation
	if operation == "configure" || operation == "deploy" {
		intent = "apply"
	}
	now := time.Now().UTC()
	return map[string]any{"planId": planID, "caller": caller, "approval": Sign(approver.t, approver.privateKey, Grant{
		AuthorizationID: "approval-" + rand.Text(), Issuer: issuer, Caller: caller,
		ProjectRoot: root, Operation: operation, PlanID: planID, PlanDigest: planDigest, Intent: intent,
		ApprovedAt: now.Add(-time.Minute).Format(time.RFC3339),
		ExpiresAt:  now.Add(time.Minute).Format(time.RFC3339)})}
}
