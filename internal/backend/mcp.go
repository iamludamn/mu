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

const choiceHint = "When the reader needs to choose a document, target or scope, use the host's Ask User capability. A choice does not authorize edits."

func (n *Notebook) toolServer(forward mcp.ToolHandler, endpoint string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "mu", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: skillHint + " " + choiceHint,
		Capabilities: &mcp.ServerCapabilities{Extensions: map[string]any{skillsExtension: struct{}{}}},
	})
	addHTMLSkill(s)
	n.addExport(s, forward)
	n.addPreview(s, forward)
	n.addWebLink(s, forward)
	s.AddReceivingMiddleware(noteLinks(endpoint))
	addTool(s, forward, &mcp.Tool{Name: "list_notes", Description: "List the paths and current revisions of notes in this notebook. " + choiceHint}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]string, error) {
		m, err := n.manifest()
		return nil, m.Notes, err
	})
	addTool(s, forward, &mcp.Tool{
		Name:        "read_note",
		Description: "Read a Markdown note and its revision by path or Mu share URL.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, Note, error) {
		note, err := n.read(in.Path)
		return nil, note, err
	})
	addTool(s, forward, &mcp.Tool{Name: "write_note", Description: "Save immediately. For review or confirmation use propose_edit instead. Create at the root or in one folder, or replace a specific revision. " + skillHint}, func(_ context.Context, _ *mcp.CallToolRequest, in writeInput) (*mcp.CallToolResult, revisionResult, error) {
		rev, id, err := n.changeWithEvent(in.Path, in.Revision, &in.Content, &in.Summary)
		return nil, revisionResult{Revision: rev, EventID: id}, err
	})
	addTool(s, forward, &mcp.Tool{Name: "delete_note", Description: "Delete one note at the supplied revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, struct{}, error) {
		_, err := n.change(in.Path, in.Revision, nil)
		return nil, struct{}{}, err
	})
	addTool(s, forward, &mcp.Tool{Name: "get_timeline", Description: "Read the current Markdown, revision and collaboration events. Marks returned user comments as read, not handled. Supply comments refs to read only selected pending user comments without marking unselected comments read. Edit the note first when needed, then use settle_comments once for the handled comments."}, func(_ context.Context, _ *mcp.CallToolRequest, in timelineInput) (*mcp.CallToolResult, timelineResult, error) {
		result, err := n.timeline(in.Path, in.SinceID, in.Comments)
		collab.FormatReplies(result.Events)
		return nil, result, err
	})
	addTool(s, forward, &mcp.Tool{Name: "post_comment", Description: "Prefer settle_comments for one summary after editing. Only for an individual or general message, post a plain text reply with real line breaks. Do not use Markdown formatting, backticks or Markdown links. Set reply_to to the specific user comment ID being answered."}, func(_ context.Context, _ *mcp.CallToolRequest, in commentInput) (*mcp.CallToolResult, commentResult, error) {
		ev := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: strings.TrimSpace(in.Body), ReplyTo: in.ReplyTo}).PlainReply()
		_, err := n.addEvents(in.Path, []collab.Event{ev})
		return nil, commentResult{ev}, err
	})
	addTool(s, forward, &mcp.Tool{Name: "settle_comments", Description: "Preferred workflow: get_timeline, edit the article with write_note when needed, then call once with only the user comments you handled. Atomically mark them addressed and post one short plain text summary. Do not reply to each comment. Retry unchanged after a lost response. On conflict reread the timeline."}, func(_ context.Context, _ *mcp.CallToolRequest, in settleInput) (*mcp.CallToolResult, commentResult, error) {
		ev, err := n.settleComments(in)
		return nil, commentResult{ev}, err
	})
	return s
}

type settleInput struct {
	Path     string              `json:"path" jsonschema:"Workspace-relative Markdown path or Mu share URL"`
	Revision string              `json:"revision" jsonschema:"Current note revision from write_note or get_timeline"`
	Comments []collab.CommentRef `json:"comments" jsonschema:"Nonempty list of distinct read but unaddressed user comments from this note. Supply id and version for each."`
	Body     string              `json:"body" jsonschema:"One concise plain text summary for the whole batch. Use real line breaks and bare URLs. No Markdown or backticks."`
}

func (n *Notebook) mcpHandler(endpoint string, web bool) http.Handler {
	s := n.toolServer(nil, endpoint)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 6*cloud.MaxNoteBytes + 65536,
		DisableLocalhostProtection: endpoint != "", // The outer handler checks Host on every request in this mode.
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		origin := endpoint
		if origin == "" {
			scheme := "http://"
			if r.TLS != nil {
				scheme = "https://"
			}
			origin = scheme + r.Host
			ctx = context.WithValue(ctx, noteOriginKey{}, origin)
		}
		if web && (endpoint != "" || directLoopback(r)) {
			ctx = context.WithValue(ctx, webOriginKey{}, origin)
		}
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

type timelineInput struct {
	Path     string              `json:"path"`
	SinceID  string              `json:"since_id,omitempty" jsonschema:"Return events strictly after this event ID. An unknown ID returns the full timeline."`
	Comments []collab.CommentRef `json:"comments,omitempty" jsonschema:"Optional list of pending user comments (id and version) to read without marking unselected comments read. Cannot be combined with since_id."`
}

type commentInput struct {
	Path    string `json:"path"`
	Body    string `json:"body" jsonschema:"Multiline plain text only. Use real line breaks and bare URLs. Avoid Markdown formatting such as **bold** or backticks or [label](url)."`
	ReplyTo string `json:"reply_to,omitempty" jsonschema:"User comment ID being answered"`
}

type commentResult struct {
	Event collab.Event `json:"event"`
}
