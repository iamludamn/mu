package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type proposalInput struct {
	Path        string  `json:"path" jsonschema:"Existing note path or Mu share link."`
	Revision    string  `json:"revision" jsonschema:"Exact revision from read_note or preview_note."`
	Summary     string  `json:"summary" jsonschema:"Short description shown to the reviewer and saved in the timeline (60 characters)."`
	Content     *string `json:"content,omitempty" jsonschema:"Complete proposed Markdown. Omit when using quote and replacement."`
	Quote       string  `json:"quote,omitempty" jsonschema:"Exact original Markdown to replace. Must be unique unless quote_start is provided."`
	QuoteStart  int     `json:"quote_start,omitempty" jsonschema:"One-based UTF-16 position of quote in the original Markdown."`
	Replacement *string `json:"replacement,omitempty" jsonschema:"New Markdown for just the quoted passage. Empty string deletes it."`
}

type proposalResult struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Summary  string `json:"summary"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

// The proposal never mutates the note. The app submits this exact snapshot
// through write_note on confirmation, using the original revision as its guard.
func (n *Notebook) addProposal(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	tool := &mcp.Tool{
		Name: "propose_edit", Meta: meta,
		Description: "Show a pending Mu diff in chat for user confirmation. Supply quote + replacement for a precise edit or content for a full revision. Never saves. Wait for the user's decision; do not call write_note to follow up automatically.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in proposalInput) (*mcp.CallToolResult, proposalResult, error) {
		var out proposalResult
		if err := store.ValidateNotePath(in.Path); err != nil {
			return nil, out, err
		}
		summary := collab.NormalizeSummary(in.Summary)
		if in.Revision == "" || summary == "" {
			return nil, out, errors.New("provide the current revision and a summary")
		}
		full := in.Content != nil && in.Replacement == nil && in.Quote == "" && in.QuoteStart == 0
		partial := in.Content == nil && in.Replacement != nil && in.Quote != ""
		if !full && !partial {
			return nil, out, errors.New("provide either content or quote with replacement")
		}
		note, err := n.exportNote(ctx, forward, in.Path)
		if err != nil {
			return nil, out, err
		}
		if note.Revision != in.Revision {
			return nil, out, errStale
		}
		before := note.Content
		var after string
		if in.Content != nil {
			after = *in.Content
		} else {
			at, err := excerptOffset(before, in.Quote, in.QuoteStart)
			if err != nil {
				return nil, out, err
			}
			after = before[:at] + *in.Replacement + before[at+len(in.Quote):]
		}
		if before == after {
			return nil, out, errors.New("proposal does not change the note")
		}
		if len(before) > previewLimit || len(after) > previewLimit {
			return nil, out, errors.New("review up to 128 KiB per version")
		}
		out = proposalResult{Path: in.Path, Revision: note.Revision, Summary: summary, Before: before, After: after}
		// Text-only clients can review the literal Markdown too.
		if in.Replacement != nil {
			before, after = in.Quote, *in.Replacement
		}
		diff := fmt.Sprintf("Pending review (not saved): %s — %s\n- %s\n+ %s", in.Path, summary, strings.ReplaceAll(before, "\n", "\n- "), strings.ReplaceAll(after, "\n", "\n+ "))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: diff}}}, out, nil
	})
}
