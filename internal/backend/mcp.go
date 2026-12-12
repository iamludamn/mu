package backend

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed agui.json
var aguiSpec string

type pathInput struct {
	Path string `json:"path" jsonschema:"Workspace-relative Markdown path"`
}
type writeInput struct {
	Summary  string `json:"summary,omitempty" jsonschema:"Concise summary of this update (max 60 characters). Always provide when editing."`
	Path     string `json:"path"`
	Content  string `json:"content"`
	Revision string `json:"revision,omitempty" jsonschema:"Omit to create. To edit supply the revision returned by read_note."`
}
type deleteInput struct {
	Path     string `json:"path"`
	Revision string `json:"revision" jsonschema:"Current revision from read_note"`
}
type revisionResult struct {
	EventID  string `json:"eventId"`
	Revision string `json:"revision"`
}

func (n *Notebook) mcpHandler(checkedHost bool) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "mu", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "get_agui_spec", Description: "Get Mu's OpenUI component catalog and examples for write_openui or fenced Markdown.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return nil, json.RawMessage(aguiSpec), nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "list_notes", Description: "List the paths and current revisions of notes in this notebook."}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]string, error) {
		m, err := n.manifest()
		return nil, m.Notes, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "read_note", Description: "Read a Markdown note and its revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, Note, error) {
		note, err := n.read(in.Path)
		return nil, note, err
	})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "write_openui",
		Description: "Create a note with an OpenUI block or append one at the current revision. Call get_agui_spec first. Supply raw OpenUI Lang without Markdown fences.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in openUIInput) (*mcp.CallToolResult, revisionResult, error) {
		result, err := n.writeOpenUI(in)
		return nil, result, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "write_note", Description: "Create a note or replace the Markdown of a specific revision. For interactive AGUI blocks, call get_agui_spec and include the fenced OpenUI source in content."}, func(_ context.Context, _ *mcp.CallToolRequest, in writeInput) (*mcp.CallToolResult, revisionResult, error) {
		rev, id, err := n.changeWithEvent(in.Path, in.Revision, &in.Content, &in.Summary)
		return nil, revisionResult{Revision: rev, EventID: id}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "delete_note", Description: "Delete one note at the supplied revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, struct{}, error) {
		_, err := n.change(in.Path, in.Revision, nil)
		return nil, struct{}{}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "get_timeline", Description: "Read the current Markdown, revision and collaboration events for a note."}, func(_ context.Context, _ *mcp.CallToolRequest, in timelineInput) (*mcp.CallToolResult, timelineResult, error) {
		result, err := n.timeline(in.Path, in.SinceID)
		return nil, result, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "post_comment", Description: "Post an agent comment and mark prior user comments addressed."}, func(_ context.Context, _ *mcp.CallToolRequest, in commentInput) (*mcp.CallToolResult, commentResult, error) {
		ev := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: strings.TrimSpace(in.Body)})
		_, err := n.addEvents(in.Path, []collab.Event{ev})
		return nil, commentResult{ev}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "bind_webhook", Description: "Set or remove the webhook for user comments on a note or the workspace default."}, func(_ context.Context, _ *mcp.CallToolRequest, in webhookInput) (*mcp.CallToolResult, webhookResult, error) {
		scope := in.Path
		if scope == "" {
			scope = "workspace"
		}
		err := n.setWebhook(in.Path, collab.WebhookBinding{URL: in.URL, Secret: in.Secret})
		return nil, webhookResult{Bound: strings.TrimSpace(in.URL) != "" && err == nil, Scope: scope}, err
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 6*cloud.MaxNoteBytes + 65536,
		DisableLocalhostProtection: checkedHost, // The outer handler checks Host on every request in this mode.
	})
}

type timelineInput struct {
	Path    string `json:"path"`
	SinceID string `json:"since_id,omitempty" jsonschema:"Return events strictly after this event ID. An unknown ID returns the full timeline."`
}

type commentInput struct {
	Path string `json:"path"`
	Body string `json:"body"`
}

type commentResult struct {
	Event collab.Event `json:"event"`
}

type webhookInput struct {
	Path   string `json:"path,omitempty" jsonschema:"Omit for the workspace default"`
	URL    string `json:"url" jsonschema:"HTTPS URL or loopback HTTP URL. Use an empty string to remove the binding."`
	Secret string `json:"secret,omitempty"`
}

type webhookResult struct {
	Bound bool   `json:"bound"`
	Scope string `json:"scope"`
}
