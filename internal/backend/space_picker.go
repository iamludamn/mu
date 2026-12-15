package backend

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

type optionInput struct {
	ID         string             `json:"id" jsonschema:"Unique short option ID."`
	Label      string             `json:"label,omitempty" jsonschema:"Concise label for the reader."`
	Path       string             `json:"path,omitempty" jsonschema:"Notebook-relative path, exclusive with space_id."`
	SpaceID    string             `json:"space_id,omitempty" jsonschema:"Temporary draft ID, exclusive with path."`
	Revision   string             `json:"revision,omitempty" jsonschema:"Optionally require this current revision."`
	Quote      string             `json:"quote,omitempty" jsonschema:"Exact passage instead of the entire document."`
	QuoteStart int                `json:"quote_start,omitempty" jsonschema:"One-based UTF-16 position of quote."`
	Comment    *collab.CommentRef `json:"comment,omitempty" jsonschema:"One pending comment instead of a passage or document."`
}

type pickerInput struct {
	DisplayMode   string        `json:"display_mode,omitempty"`
	Prompt        string        `json:"prompt"`
	Multiple      bool          `json:"multiple,omitempty" jsonschema:"Allow an ordered selection of multiple options."`
	RequireTarget bool          `json:"require_target,omitempty" jsonschema:"Require one selected item as the proposed target. Does not authorize edits."`
	Options       []optionInput `json:"options" jsonschema:"1 to 50 candidates, each with one existing path or space_id."`
}

type option struct {
	ID         string             `json:"id"`
	Label      string             `json:"label"`
	Path       string             `json:"path,omitempty"`
	SpaceID    string             `json:"spaceId,omitempty"`
	Revision   string             `json:"revision"`
	Quote      string             `json:"quote,omitempty"`
	QuoteStart int                `json:"quoteStart,omitempty"`
	Comment    *collab.CommentRef `json:"comment,omitempty"`
}

type pickerResult struct {
	card
	Prompt        string   `json:"prompt"`
	Multiple      bool     `json:"multiple"`
	RequireTarget bool     `json:"requireTarget"`
	SelectionID   string   `json:"selectionId"`
	Options       []option `json:"options"`
}

type selectionInput struct {
	SelectionID string   `json:"selectionId"`
	IDs         []string `json:"ids"`
	TargetID    string   `json:"targetId,omitempty"`
}

type selectionResult struct {
	SelectionID string   `json:"selectionId"`
	Options     []option `json:"options"`
	TargetID    string   `json:"targetId,omitempty"`
}

func (o *option) verify(tx *bolt.Tx) error {
	doc, err := source(tx, o.Path, o.SpaceID, o.Revision, o.Quote != "", o.Comment != nil)
	if err != nil {
		return err
	}
	o.Revision = doc.Revision
	if o.Quote != "" || o.QuoteStart != 0 {
		if o.Comment != nil {
			return errors.New("choose a passage or a comment, not both")
		}
		at, err := excerptOffset(doc.Markdown, o.Quote, o.QuoteStart)
		if err != nil {
			return err
		}
		o.QuoteStart = collab.QuoteStart(doc.Markdown[:at])
	}
	if o.Comment != nil {
		return validatePendingComments(doc.Events, []collab.CommentRef{*o.Comment})
	}
	return nil
}

func (n *Notebook) addPicker(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	addTool(s, forward, spaceTool("mu_select", "Let the reader choose the scope, order and optional target among current notes, drafts, passages or pending comments. Wait for their explicit selection. Never treat selection or silent context as permission to modify anything.", meta),
		func(_ context.Context, _ *mcp.CallToolRequest, in pickerInput) (*mcp.CallToolResult, pickerResult, error) {
			var out pickerResult
			mode, err := newCard("select", in.DisplayMode)
			if err != nil {
				return nil, out, err
			}
			if strings.TrimSpace(in.Prompt) == "" || len(in.Options) < 1 || len(in.Options) > 50 {
				return nil, out, errors.New("provide a prompt and 1 to 50 options")
			}
			raw, err := json.Marshal(in)
			if err != nil || len(raw) > previewLimit {
				return nil, out, errors.New("selection exceeds 128 KiB")
			}
			out.card, out.Prompt, out.Multiple, out.RequireTarget = mode, in.Prompt, in.Multiple, in.RequireTarget
			err = n.db.Update(func(tx *bolt.Tx) error {
				seen := map[string]bool{}
				for _, v := range in.Options {
					if strings.TrimSpace(v.ID) == "" || seen[v.ID] {
						return errors.New("provide a unique nonempty id for each option")
					}
					seen[v.ID] = true
					o := option{
						ID: v.ID, Label: cmp.Or(strings.TrimSpace(v.Label), v.Path, v.ID),
						Path: v.Path, SpaceID: v.SpaceID, Revision: v.Revision,
						Quote: v.Quote, QuoteStart: v.QuoteStart, Comment: v.Comment,
					}
					if err := o.verify(tx); err != nil {
						return err
					}
					out.Options = append(out.Options, o)
				}
				var err error
				out.SelectionID, err = rememberCard(tx.Bucket(selections), out)
				return err
			})
			if err != nil {
				return nil, out, err
			}
			raw, _ = json.Marshal(out.Options)
			task := "Choose one ID"
			if out.Multiple {
				task = "Choose one or more IDs in order"
			}
			if out.RequireTarget {
				task += " and designate one selected ID as the target"
			}
			return textContent(out.Prompt + "\n" + task + ". No edits authorized.\n" + string(raw)), out, nil
		})
	addTool(s, forward, appTool("mu_confirm_selection", "Recheck only the reader-selected options and target against current versions. Does not authorize edits.", true),
		func(_ context.Context, _ *mcp.CallToolRequest, in selectionInput) (*mcp.CallToolResult, selectionResult, error) {
			var out selectionResult
			err := n.db.View(func(tx *bolt.Tx) error {
				var p pickerResult
				if err := recallCard(tx.Bucket(selections), in.SelectionID, &p); err != nil {
					return err
				}
				if len(in.IDs) == 0 || len(in.IDs) > len(p.Options) || !p.Multiple && len(in.IDs) != 1 {
					return errors.New("invalid selection count")
				}
				available := map[string]option{}
				for _, v := range p.Options {
					available[v.ID] = v
				}
				targetSelected := false
				for _, id := range in.IDs {
					o, ok := available[id]
					if !ok {
						return errors.New("duplicate or unknown selection")
					}
					delete(available, id)
					if err := o.verify(tx); err != nil {
						return errors.New("selected document or comment changed; request a new selection")
					}
					if id == in.TargetID {
						targetSelected = true
					}
					out.Options = append(out.Options, o)
				}
				if p.RequireTarget && !targetSelected || !p.RequireTarget && in.TargetID != "" {
					return errors.New("target must be selected and requested by the picker")
				}
				out.SelectionID, out.TargetID = in.SelectionID, in.TargetID
				return nil
			})
			return nil, out, err
		})
}
