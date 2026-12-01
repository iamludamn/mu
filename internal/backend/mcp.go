package backend

import (
	"context"
	"net/http"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type pathInput struct {
	Path string `json:"path" jsonschema:"Workspace-relative Markdown path"`
}
type writeInput struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Revision string `json:"revision,omitempty" jsonschema:"Omit to create. To edit supply the revision returned by read_note."`
}
type deleteInput struct {
	Path     string `json:"path"`
	Revision string `json:"revision" jsonschema:"Current revision from read_note"`
}
type revisionResult struct {
	Revision string `json:"revision"`
}

func (n *Notebook) mcpHandler(checkedHost bool) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "mu", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "list_notes", Description: "List the paths and current revisions of notes in this notebook."}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]string, error) {
		m, err := n.manifest()
		return nil, m.Notes, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "read_note", Description: "Read a Markdown note and its revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, Note, error) {
		note, err := n.read(in.Path)
		return nil, note, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "write_note", Description: "Create a note or replace the Markdown of a specific revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in writeInput) (*mcp.CallToolResult, revisionResult, error) {
		rev, err := n.change(in.Path, in.Revision, &in.Content)
		return nil, revisionResult{rev}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "delete_note", Description: "Delete one note at the supplied revision."}, func(_ context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, struct{}, error) {
		_, err := n.change(in.Path, in.Revision, nil)
		return nil, struct{}{}, err
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 6*cloud.MaxNoteBytes + 65536,
		DisableLocalhostProtection: checkedHost, // The outer handler checks Host on every request in this mode.
	})
}
