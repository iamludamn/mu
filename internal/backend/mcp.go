package backend

import (
	"context"
	"net/http"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type pathInput struct {
	Path string `json:"path" jsonschema:"Workspace-relative Markdown path or full Mu share URL"`
}
type writeInput struct {
	Summary  string `json:"summary,omitempty" jsonschema:"Concise summary of this update (max 60 characters). Always provide when editing."`
	Path     string `json:"path" jsonschema:"Workspace-relative Markdown path or full Mu share URL"`
	Content  string `json:"content"`
	Revision string `json:"revision,omitempty" jsonschema:"Omit to create. To edit supply the revision returned by read_note."`
}
type deleteInput struct {
	Path     string `json:"path" jsonschema:"Workspace-relative Markdown path or full Mu share URL"`
	Revision string `json:"revision" jsonschema:"Current revision from read_note"`
}
type revisionResult struct {
	EventID  string `json:"eventId"`
	Revision string `json:"revision"`
}

// Keep the HTTP server and stdio bridge on identical tool names and input
// schemas. A bridge can advertise tools before the remote host is reachable.
func addTool[In, Out any](s *mcp.Server, forward mcp.ToolHandler, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	if forward == nil {
		mcp.AddTool(s, tool, handler)
		return
	}
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, _ In) (*mcp.CallToolResult, any, error) {
		result, err := forward(ctx, req)
		return result, nil, err
	})
}

func (n *Notebook) toolServer(forward mcp.ToolHandler, endpoint string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "mu", Version: "1.0.0"}, nil)
	s.AddReceivingMiddleware(noteLinks(endpoint))
	addTool(s, forward, &mcp.Tool{Name: "list_notes", Description: "List the paths and current revisions of notes in this notebook."}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]string, error) {
		m, err := n.manifest()
		return nil, m.Notes, err
	})
	addTool(s, forward, &mcp.Tool{Name: "read_note", Description: "Read a Markdown note and its revision by path or Mu share URL."}, func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, Note, error) {
		note, err := n.read(in.Path)
		return nil, note, err
	})
	addTool(s, forward, &mcp.Tool{Name: "write_note", Description: "Create a note or replace the Markdown of a specific revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in writeInput) (*mcp.CallToolResult, revisionResult, error) {
		rev, id, err := n.changeWithEvent(in.Path, in.Revision, &in.Content, &in.Summary)
		return nil, revisionResult{Revision: rev, EventID: id}, err
	})
	addTool(s, forward, &mcp.Tool{Name: "delete_note", Description: "Delete one note at the supplied revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, struct{}, error) {
		_, err := n.change(in.Path, in.Revision, nil)
		return nil, struct{}{}, err
	})
	addTool(s, forward, &mcp.Tool{Name: "get_timeline", Description: "Read the current Markdown, revision and collaboration events for a note."}, func(_ context.Context, _ *mcp.CallToolRequest, in timelineInput) (*mcp.CallToolResult, timelineResult, error) {
		result, err := n.timeline(in.Path, in.SinceID)
		return nil, result, err
	})
	addTool(s, forward, &mcp.Tool{Name: "post_comment", Description: "Post an agent comment and mark prior user comments addressed."}, func(_ context.Context, _ *mcp.CallToolRequest, in commentInput) (*mcp.CallToolResult, commentResult, error) {
		ev := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: strings.TrimSpace(in.Body)})
		_, err := n.addEvents(in.Path, []collab.Event{ev})
		return nil, commentResult{ev}, err
	})
	addTool(s, forward, &mcp.Tool{Name: "bind_webhook", Description: "Set or remove the webhook for user comments on a note or the workspace default."}, func(_ context.Context, _ *mcp.CallToolRequest, in webhookInput) (*mcp.CallToolResult, webhookResult, error) {
		scope := in.Path
		if scope == "" {
			scope = "workspace"
		}
		err := n.setWebhook(in.Path, collab.WebhookBinding{URL: in.URL, Secret: in.Secret})
		return nil, webhookResult{Bound: strings.TrimSpace(in.URL) != "" && err == nil, Scope: scope}, err
	})
	return s
}

func (n *Notebook) mcpHandler(endpoint string) http.Handler {
	s := n.toolServer(nil, endpoint)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 6*cloud.MaxNoteBytes + 65536,
		DisableLocalhostProtection: endpoint != "", // The outer handler checks Host on every request in this mode.
	})
	if endpoint != "" {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme := "http://"
		if r.TLS != nil {
			scheme = "https://"
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), noteOriginKey{}, scheme+r.Host)))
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
