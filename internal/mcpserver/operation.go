package mcpserver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/projectious-work/ainfra/internal/app"
)

const (
	operationURI = "ainfra://operations/v1/"
	planURI      = "ainfra://plans/v1/"
)

// OperationInput selects one durable operation of the startup project.
type OperationInput struct {
	OperationID string `json:"operationId" jsonschema:"run ID, or plan ID of an authoring, template, or reconciliation change"`
}

func addOperationTools(server *mcp.Server, limiter *requestLimiter, session app.MCPServeSession) {
	addBoundedTool(server, limiter, readOnlyTool("ainfra_operation_inspect", "inspect durable ainfra operation",
		"Return the retained state of one operation, also after a lost session. Never repeats it.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, input OperationInput) (*mcp.CallToolResult, Envelope[app.MCPOperation], error) {
			const name = "ainfra_operation_inspect"
			result, err := session.InspectOperation(input.OperationID)
			if err != nil {
				return envelope[app.MCPOperation](name, nil, err, "AINFRA-E4602", "operation",
					"Select an operation ID that an ainfra tool returned for this project.")
			}
			return envelope(name, &result, nil, "", "", "")
		})
	addEvidenceResource(server, limiter, operationURI, "ainfra-operation", "retained ainfra operation",
		"Sanitized state, approvals, and recovery requirement of one operation.",
		func(id string) (any, error) { return session.InspectOperation(id) })
	if !session.DeploymentBound() {
		return
	}
	addBoundedTool(server, limiter, readOnlyTool("ainfra_plan_explain", "explain saved ainfra plan",
		"Return sanitized facts of one saved plan. Does not replace the plan or its review.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, input RetainedArtifactInput) (*mcp.CallToolResult, Envelope[app.MCPPlanExplanation], error) {
			const name = "ainfra_plan_explain"
			result, err := session.ExplainPlan(input.RunID)
			if err != nil {
				return envelope[app.MCPPlanExplanation](name, nil, err, "AINFRA-E4603", "plan",
					"Select a run ID from ainfra_plan_create or ainfra_status.")
			}
			return envelope(name, &result, nil, "", "", "")
		})
	addEvidenceResource(server, limiter, planURI, "ainfra-plan", "saved ainfra plan summary",
		"Sanitized facts of one saved plan. Not a substitute for reviewing the plan.",
		func(id string) (any, error) { return session.ExplainPlan(id) })
}

func addEvidenceResource(server *mcp.Server, limiter *requestLimiter, prefix, name, title, description string,
	load func(string) (any, error),
) {
	server.AddResourceTemplate(&mcp.ResourceTemplate{Name: name, Title: title, Description: description,
		MIMEType: "application/json", URITemplate: prefix + "{id}"},
		boundedResourceHandler(limiter, name, func(_ context.Context, request *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			value, err := load(strings.TrimPrefix(request.Params.URI, prefix))
			if err != nil {
				return nil, mcp.ResourceNotFoundError(request.Params.URI)
			}
			contents, err := json.Marshal(value)
			if err != nil {
				return nil, err
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: request.Params.URI, MIMEType: "application/json", Text: string(contents)}}}, nil
		}))
}

// addToolCatalog publishes the fixed classification of every tool that this
// binary can offer, independent of the capabilities of the session.
func addToolCatalog(server *mcp.Server, limiter *requestLimiter) {
	type entry struct {
		SideEffect          string `json:"sideEffect"`
		RequiredCapability  string `json:"requiredCapability,omitempty"`
		IndependentApproval bool   `json:"independentApproval"`
		UntrustedContent    bool   `json:"untrustedContent"`
	}
	tools := make(map[string]entry, len(toolPolicies))
	for name, policy := range toolPolicies {
		tools[name] = entry{policy.effect, policy.capability, policy.approval, policy.untrusted}
	}
	contents, err := json.Marshal(struct {
		APIVersion string           `json:"apiVersion"`
		Tools      map[string]entry `json:"tools"`
	}{"ainfra.tools/v1", tools})
	if err != nil {
		panic(err)
	}
	addTextResource(server, limiter, &mcp.Resource{Name: "ainfra-tools-v1", Title: "ainfra tool classification",
		Description: "Side effect, required capability, and approval requirement of every ainfra tool.",
		MIMEType:    "application/json", URI: "ainfra://tools/v1"}, string(contents))
}
