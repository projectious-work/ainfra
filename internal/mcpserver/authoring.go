package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/authoring"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/guide"
	"github.com/projectious-work/ainfra/internal/output"
)

// Envelope is the shared versioned result contract of every tool.
type Envelope[T any] struct {
	APIVersion  string                  `json:"apiVersion"`
	Tool        string                  `json:"tool"`
	OK          bool                    `json:"ok"`
	Result      *T                      `json:"result"`
	Diagnostics []diagnostic.Diagnostic `json:"diagnostics"`
	Guidance    Guidance                `json:"guidance"`
}

// GuideInput optionally selects one bundled topic.
type GuideInput struct {
	Topic string `json:"topic,omitempty" jsonschema:"guide topic; omit for the index"`
}

// GuideResult contains the short index or exactly one topic.
type GuideResult struct {
	Topics []guide.Entry `json:"topics,omitempty"`
	Topic  *guide.Topic  `json:"topic,omitempty"`
}

// AuthoringInspectInput is closed because the workspace is startup-fixed.
type AuthoringInspectInput struct{}

// AuthoringReadInput selects one workspace-relative authored file.
type AuthoringReadInput struct {
	Path string `json:"path" jsonschema:"path below templates/NAME/ or deployments/NAME/"`
}

// AuthoringChange replaces or creates one complete file.
type AuthoringChange struct {
	Path           string `json:"path" jsonschema:"path below templates/NAME/ or deployments/NAME/"`
	Content        string `json:"content" jsonschema:"complete new UTF-8 file content"`
	ExpectedDigest string `json:"expectedDigest" jsonschema:"digest from ainfra.authoring.read, or absent for a new file"`
}

// AuthoringPlanInput carries one complete change set.
type AuthoringPlanInput struct {
	Changes []AuthoringChange `json:"changes" jsonschema:"complete change set"`
}

// AuthoringWriteInput binds the identical change set to its approval.
type AuthoringWriteInput struct {
	Changes  []AuthoringChange `json:"changes" jsonschema:"change set identical to the reviewed preview"`
	PlanID   string            `json:"planId" jsonschema:"reviewed authoring plan ID"`
	Caller   string            `json:"caller" jsonschema:"authenticated caller ID"`
	Approval string            `json:"approval" jsonschema:"opaque independent approval artifact"`
	CorrelationInput
}

// AuthoringValidateInput selects authored objects to validate.
type AuthoringValidateInput struct {
	Template   string `json:"template,omitempty" jsonschema:"template name below templates/"`
	Deployment string `json:"deployment,omitempty" jsonschema:"deployment name below deployments/"`
}

func envelope[T any](tool string, result *T, err error, code, component, next string) (*mcp.CallToolResult, Envelope[T], error) {
	value := Envelope[T]{APIVersion: output.APIVersion, Tool: tool, OK: err == nil, Result: result,
		Diagnostics: []diagnostic.Diagnostic{}}
	if err == nil {
		return nil, value, nil
	}
	value.Diagnostics = append(value.Diagnostics, diagnostic.Diagnostic{Code: code,
		Severity: diagnostic.SeverityError, Message: err.Error(), Component: component, NextAction: next})
	return &mcp.CallToolResult{IsError: true}, value, nil
}

func readOnlyTool(name, title, description string, openWorld bool) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{Title: title,
		ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: boolPointer(openWorld)}}
}

func addGuide(server *mcp.Server, limiter *requestLimiter) {
	addBoundedTool(server, limiter, readOnlyTool("ainfra.guide", "ainfra guide",
		"Return the guide index, or one version-matched procedure. Guidance never authorizes an operation.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, input GuideInput) (*mcp.CallToolResult, Envelope[GuideResult], error) {
			const name = "ainfra.guide"
			if input.Topic == "" {
				return envelope(name, &GuideResult{Topics: guide.Index()}, nil, "", "", "")
			}
			topic, found := guide.Lookup(input.Topic)
			if !found {
				return envelope[GuideResult](name, nil, errUnknownTopic, "AINFRA-E5101", "guide",
					"Call ainfra.guide without a topic for the index.")
			}
			return envelope(name, &GuideResult{Topic: &topic}, nil, "", "", "")
		})
	for _, entry := range guide.Index() {
		topic, _ := guide.Lookup(entry.Topic)
		addTextResource(server, limiter, &mcp.Resource{Name: "ainfra-guide-" + entry.Topic,
			Title: "ainfra guide: " + entry.Topic, Description: entry.Summary,
			MIMEType: "text/markdown", URI: guide.URI(entry.Topic)}, topic.Markdown())
	}
	files, err := guide.Example()
	if err != nil {
		panic(err)
	}
	example, err := json.Marshal(struct {
		APIVersion string              `json:"apiVersion"`
		Files      []guide.ExampleFile `json:"files"`
	}{APIVersion: "ainfra.example/v1", Files: files})
	if err != nil {
		panic(err)
	}
	addTextResource(server, limiter, &mcp.Resource{Name: "ainfra-example-minimal",
		Title:       "provider-free ainfra example",
		Description: "Complete minimal template and deployment with workspace-relative paths.",
		MIMEType:    "application/json", URI: guide.ExampleURI}, string(example))
}

func addTextResource(server *mcp.Server, limiter *requestLimiter, resource *mcp.Resource, contents string) {
	resource.Size = int64(len(contents))
	addBoundedResource(server, limiter, resource,
		func(_ context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: resource.URI, MIMEType: resource.MIMEType, Text: contents}}}, nil
		})
}

func addAuthoringTools(server *mcp.Server, limiter *requestLimiter, session app.MCPServeSession) {
	const code, component = "AINFRA-E5201", "authoring"
	addBoundedTool(server, limiter, readOnlyTool("ainfra.authoring.inspect", "inspect authoring workspace",
		"List authored files and their digests in the startup workspace.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, _ AuthoringInspectInput) (*mcp.CallToolResult, Envelope[app.MCPAuthoringWorkspace], error) {
			result, err := session.InspectAuthoring()
			return envelope("ainfra.authoring.inspect", &result, err, code, component, "Inspect the workspace permissions and layout.")
		})
	addBoundedTool(server, limiter, readOnlyTool("ainfra.authoring.read", "read authored file",
		"Read one authored file and the digest required to revise it.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, input AuthoringReadInput) (*mcp.CallToolResult, Envelope[app.MCPAuthoringFile], error) {
			result, err := session.ReadAuthoring(input.Path)
			return envelope("ainfra.authoring.read", &result, err, code, component, "Select a path from ainfra.authoring.inspect.")
		})
	addBoundedTool(server, limiter, readOnlyTool("ainfra.authoring.plan", "preview authoring changes",
		"Validate one change set and return the plan identity to approve. Writes nothing.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, input AuthoringPlanInput) (*mcp.CallToolResult, Envelope[authoring.Plan], error) {
			result, err := session.PlanAuthoring(authoringChanges(input.Changes))
			if err != nil {
				return envelope[authoring.Plan]("ainfra.authoring.plan", nil, err, code, component, "Read current files and correct the change set.")
			}
			return envelope("ainfra.authoring.plan", &result, nil, "", "", "")
		})
	addBoundedTool(server, limiter, &mcp.Tool{Name: "ainfra.authoring.write",
		Description: "Write one exact independently authorized change set. Does not change infrastructure.",
		Annotations: &mcp.ToolAnnotations{Title: "write authorized authoring changes", ReadOnlyHint: false,
			DestructiveHint: boolPointer(true), IdempotentHint: false, OpenWorldHint: boolPointer(false)}},
		func(ctx context.Context, _ *mcp.CallToolRequest, input AuthoringWriteInput) (*mcp.CallToolResult, Envelope[app.MCPAuthoringWriteResult], error) {
			result, err := session.WriteAuthoringAuthorized(ctx, app.MCPExecutionRequest{PlanID: input.PlanID,
				Caller: input.Caller, Approval: input.Approval, CorrelationID: input.CorrelationID}, authoringChanges(input.Changes))
			if err != nil && len(result.Written) == 0 {
				return envelope[app.MCPAuthoringWriteResult]("ainfra.authoring.write", nil, err, code, component,
					"Preview the current change set and obtain fresh independent approval.")
			}
			return envelope("ainfra.authoring.write", &result, err, code, component,
				"Read the files listed as written, then preview the remaining changes.")
		})
	addBoundedTool(server, limiter, readOnlyTool("ainfra.authoring.validate", "validate authored files",
		"Check ainfra contracts, OpenTofu, and Ansible syntax in a private copy without changing infrastructure.", true),
		func(ctx context.Context, _ *mcp.CallToolRequest, input AuthoringValidateInput) (*mcp.CallToolResult, Envelope[app.MCPAuthoringValidation], error) {
			const name = "ainfra.authoring.validate"
			result, err := session.ValidateAuthoring(ctx, input.Template, input.Deployment)
			if err != nil {
				return envelope[app.MCPAuthoringValidation](name, nil, err, code, component, "Select names from ainfra.authoring.inspect.")
			}
			if !result.Complete {
				err = errIncompleteValidation
			}
			return envelope(name, &result, err, "AINFRA-E5202", component, "Fix failed checks and provide the prerequisites of skipped checks.")
		})
}

func authoringChanges(input []AuthoringChange) []authoring.Change {
	changes := make([]authoring.Change, len(input))
	for index, change := range input {
		changes[index] = authoring.Change{Path: change.Path, Content: change.Content, ExpectedDigest: change.ExpectedDigest}
	}
	return changes
}
