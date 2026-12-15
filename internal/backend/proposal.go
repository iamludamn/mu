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
	QuoteStart int    `json:"quoteStart,omitempty"`
	Path       string `json:"path"`
	Revision   string `json:"revision"`
	Summary    string `json:"summary"`
	Before     string `json:"before"`
	After      string `json:"after"`
}

// A positive QuoteStart distinguishes an independently reviewable passage from a full revision.
func (n *Notebook) addProposal(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	tool := &mcp.Tool{
		Name: "propose_edit", Meta: meta,
		Description: "Show one pending change in chat. Prefer one quote + replacement call per independent passage. Explain the reason between calls. Reuse the same original revision for disjoint changes. Use content only for a single whole-document review. Never saves. Wait for the reader to accept each change. Do not call write_note automatically.",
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
			out.QuoteStart = collab.QuoteStart(before[:at])
			before, after = in.Quote, *in.Replacement
		}
		if before == after {
			return nil, out, errors.New("proposal does not change the note")
		}
		if len(before) > previewLimit || len(after) > previewLimit {
			return nil, out, errors.New("review up to 128 KiB per version")
		}
		out.Path, out.Revision, out.Summary = in.Path, note.Revision, summary
		out.Before, out.After = before, after
		diff := fmt.Sprintf("Pending review (not saved): %s — %s\n- %s\n+ %s", in.Path, summary, strings.ReplaceAll(before, "\n", "\n- "), strings.ReplaceAll(after, "\n", "\n+ "))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: diff}}}, out, nil
	})
}
