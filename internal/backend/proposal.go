package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

type proposalInput struct {
	Path        string              `json:"path" jsonschema:"Existing note path or Mu share link."`
	Revision    string              `json:"revision" jsonschema:"Exact revision from read_note or preview_note."`
	Summary     string              `json:"summary" jsonschema:"Short description shown to the reviewer and saved in the timeline (60 characters)."`
	Content     *string             `json:"content,omitempty" jsonschema:"Complete proposed Markdown. Omit when using quote and replacement."`
	Quote       string              `json:"quote,omitempty" jsonschema:"Exact original Markdown to replace. Must be unique unless quote_start is provided."`
	QuoteStart  int                 `json:"quote_start,omitempty" jsonschema:"One-based UTF-16 position of quote in the original Markdown."`
	Replacement *string             `json:"replacement,omitempty" jsonschema:"New Markdown for just the quoted passage. Empty string deletes it."`
	Comments    []collab.CommentRef `json:"comments,omitempty" jsonschema:"Optional pending user comments (id and version) addressed by this passage edit. Validated without marking read and settled only after the reader accepts this diff."`
}

type proposalResult struct {
	QuoteStart int                 `json:"quoteStart,omitempty"`
	Path       string              `json:"path,omitempty"`
	Revision   string              `json:"revision"`
	Summary    string              `json:"summary"`
	Before     string              `json:"before"`
	After      string              `json:"after"`
	Comments   []collab.CommentRef `json:"comments,omitempty"`
}

func (n *Notebook) readActivity(ctx context.Context, forward mcp.ToolHandler, path string) ([]collab.Event, error) {
	if forward == nil {
		var items []collab.Event
		err := n.db.View(func(tx *bolt.Tx) error {
			key := []byte(path)
			if tx.Bucket(revisions).Get(key) == nil {
				return fs.ErrNotExist
			}
			var err error
			items, err = readEvents(tx, key)
			return err
		})
		return items, err
	}
	args, _ := json.Marshal(pathInput{Path: path})
	result, err := forward(ctx, &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "mu_activity", Arguments: args}})
	if err != nil {
		return nil, err
	}
	var out eventList
	raw, err := json.Marshal(result.StructuredContent)
	if result.IsError || err != nil || json.Unmarshal(raw, &out) != nil {
		return nil, errors.New("cannot verify comments; check note path and Mu server version")
	}
	return out.Events, nil
}

// A positive QuoteStart distinguishes an independently reviewable passage from a full revision.
func (n *Notebook) addProposal(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	tool := &mcp.Tool{
		Name: "propose_edit", Meta: meta,
		Description: "Show one pending change in chat. Prefer one quote + replacement call per independent passage. Explain the reason between calls. Reuse the same original revision for disjoint changes. Supply comments refs on a passage edit when that single change addresses them; they stay pending until accepted. Use content only for a single whole-document review. Never saves. Wait for the reader to accept each change. Do not call write_note or settle_comments automatically.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in proposalInput) (*mcp.CallToolResult, proposalResult, error) {
		var out proposalResult
		if err := store.ValidateNotePath(in.Path); err != nil {
			return nil, out, err
		}
		note, err := n.exportNote(ctx, forward, in.Path)
		if err != nil {
			return nil, out, err
		}
		if note.Revision != in.Revision {
			return nil, out, errStale
		}
		var items []collab.Event
		if len(in.Comments) > 0 {
			items, err = n.readActivity(ctx, forward, in.Path)
			if err != nil {
				return nil, out, err
			}
		}
		out, err = prepareProposal(in, note.Content, items)
		if err != nil {
			return nil, out, err
		}
		return out.diff(in.Path), out, nil
	})
}

func prepareProposal(in proposalInput, markdown string, items []collab.Event) (proposalResult, error) {
	var out proposalResult
	summary := collab.NormalizeSummary(in.Summary)
	if in.Revision == "" || summary == "" {
		return out, errors.New("provide the current revision and a summary")
	}
	full := in.Content != nil && in.Replacement == nil && in.Quote == "" && in.QuoteStart == 0
	partial := in.Content == nil && in.Replacement != nil && in.Quote != ""
	if !full && !partial {
		return out, errors.New("provide either content or quote with replacement")
	}
	if len(in.Comments) > 0 && !partial {
		return out, errors.New("comments applies only to passage edits (quote and replacement)")
	}
	refs, err := uniqueCommentRefs(in.Comments)
	if err != nil {
		return out, err
	}
	if len(refs) > 0 {
		if err := validatePendingComments(items, refs); err != nil {
			return out, err
		}
		out.Comments = refs
	}
	before := markdown
	var after string
	if in.Content != nil {
		after = *in.Content
	} else {
		at, err := excerptOffset(before, in.Quote, in.QuoteStart)
		if err != nil {
			return out, err
		}
		out.QuoteStart = collab.QuoteStart(before[:at])
		before, after = in.Quote, *in.Replacement
	}
	if before == after {
		return out, errors.New("proposal does not change the note")
	}
	if len(before) > previewLimit || len(after) > previewLimit {
		return out, errors.New("review up to 128 KiB per version")
	}
	out.Path, out.Revision, out.Summary = in.Path, in.Revision, summary
	out.Before, out.After = before, after
	return out, nil
}

func (p proposalResult) diff(target string) *mcp.CallToolResult {
	return textContent(fmt.Sprintf("Pending review (not saved): %s — %s\n- %s\n+ %s", target, p.Summary, strings.ReplaceAll(p.Before, "\n", "\n- "), strings.ReplaceAll(p.After, "\n", "\n+ ")))
}
