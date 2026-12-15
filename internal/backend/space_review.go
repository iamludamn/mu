package backend

import (
	"cmp"
	"context"
	"errors"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

type reviewInput struct {
	DisplayMode string              `json:"display_mode,omitempty"`
	SpaceID     string              `json:"space_id,omitempty" jsonschema:"Temporary document from mu_edit. Omit path."`
	Path        string              `json:"path,omitempty" jsonschema:"Existing note path or share URL. Omit space_id."`
	Revision    string              `json:"revision" jsonschema:"Exact current revision from mu_view, mu_edit or read_note."`
	Summary     string              `json:"summary" jsonschema:"Short explanation for the reader, up to 60 characters."`
	Content     *string             `json:"content,omitempty" jsonschema:"Complete new Markdown for a whole-document review only."`
	Quote       string              `json:"quote,omitempty" jsonschema:"Exact original passage. Must be unique unless quote_start is provided."`
	QuoteStart  int                 `json:"quote_start,omitempty" jsonschema:"One-based UTF-16 position of quote in the original Markdown."`
	Replacement *string             `json:"replacement,omitempty" jsonschema:"Replacement for just the quote. Empty string deletes the passage."`
	Comments    []collab.CommentRef `json:"comments,omitempty" jsonschema:"Only pending reader comments addressed by this passage change. Settled upon acceptance."`
}

type reviewResult struct {
	card
	proposalResult
	SpaceID    string `json:"spaceId,omitempty"`
	ProposalID string `json:"proposalId"`
}

type applyInput struct {
	ProposalID string `json:"proposalId"`
	Confirmed  bool   `json:"confirmed"`
}

func (n *Notebook) addReview(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	addTool(s, forward, spaceTool("mu_propose", "Ask the reader to review one change to a note (path) or temporary draft (space_id). Prefer one quote + replacement per independent passage. Use content only for whole-document review. Nothing is applied until the reader accepts. Wait for an explicit decision. Never call write_note or settle_comments automatically.", meta),
		func(_ context.Context, _ *mcp.CallToolRequest, in reviewInput) (*mcp.CallToolResult, reviewResult, error) {
			var out reviewResult
			mode, err := newCard("propose", in.DisplayMode)
			if err != nil {
				return nil, out, err
			}
			out.card, out.SpaceID = mode, in.SpaceID
			err = n.db.Update(func(tx *bolt.Tx) error {
				doc, err := source(tx, in.Path, in.SpaceID, in.Revision, true, len(in.Comments) > 0)
				if err != nil {
					return err
				}
				out.proposalResult, err = prepareProposal(proposalInput{
					Path: in.Path, Revision: in.Revision, Summary: in.Summary, Content: in.Content,
					Quote: in.Quote, QuoteStart: in.QuoteStart, Replacement: in.Replacement, Comments: in.Comments,
				}, doc.Markdown, doc.Events)
				if err != nil {
					return err
				}
				if in.SpaceID != "" && len(doc.Markdown)-len(out.Before)+len(out.After) > previewLimit {
					return errors.New("draft would exceed 128 KiB")
				}
				out.ProposalID, err = rememberCard(tx.Bucket(reviews), out)
				return err
			})
			if err != nil {
				return nil, out, err
			}
			return out.diff(cmp.Or(in.Path, "space_id="+in.SpaceID) + " revision=" + in.Revision), out, nil
		})
	addTool(s, forward, appTool("mu_apply_proposal", "Apply only after the reader explicitly accepts the displayed proposal.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, in applyInput) (*mcp.CallToolResult, acceptResult, error) {
			var out acceptResult
			if !in.Confirmed {
				return nil, out, errors.New("explicit acceptance required")
			}
			err := n.db.Update(func(tx *bolt.Tx) error {
				var p reviewResult
				b := tx.Bucket(reviews)
				if err := recallCard(b, in.ProposalID, &p); err != nil {
					return err
				}
				// Consume in the same transaction as the write. On validation
				// failure neither the card nor the document is changed.
				if err := b.Delete([]byte(in.ProposalID)); err != nil {
					return err
				}
				if p.SpaceID != "" {
					return p.applyDraft(tx, &out)
				}
				if p.QuoteStart > 0 {
					return applyPassage(tx, acceptInput{passageInput: passageInput{
						Path: p.Path, Revision: p.Revision, Before: p.Before, QuoteStart: p.QuoteStart,
					}, Summary: p.Summary, After: p.After, Comments: p.Comments}, &out)
				}
				key := []byte(p.Path)
				if string(tx.Bucket(revisions).Get(key)) != p.Revision {
					return errStale
				}
				r, err := saveRevision(tx, key, p.After, &p.Summary, nil)
				out.revisionResult = r
				return err
			})
			return nil, out, err
		})
}

// Draft versions are opaque. Keep only the UTF-16 ranges of consecutive
// accepted passages, never a second copy of each document. A manual edit,
// comment or full rewrite breaks this chain.
type draftChange struct {
	Base              string
	Start, End, Delta int
}

func (p reviewResult) draftPosition(d draft) (int, error) {
	start := p.QuoteStart
	if d.Revision == p.Revision {
		return start, nil
	}
	if start == 0 {
		return 0, errDraftChanged
	}
	length := collab.QuoteStart(p.Before) - 1
	found := false
	for _, change := range d.Changes {
		if change.Base == p.Revision {
			found = true
		}
		if !found {
			continue
		}
		if change.End <= start {
			start += change.Delta
		} else if change.Start < start+length {
			return 0, errDraftChanged
		}
	}
	if !found {
		return 0, errDraftChanged
	}
	return start, nil
}

func (p reviewResult) applyDraft(tx *bolt.Tx, out *acceptResult) error {
	d, err := readDraft(tx, p.SpaceID, "")
	if err != nil {
		return err
	}
	start, err := p.draftPosition(d)
	if err != nil {
		return err
	}
	if start == 0 {
		d.Markdown = p.After
		d.Changes = nil
	} else {
		at, err := excerptOffset(d.Markdown, p.Before, start)
		if err != nil {
			return errDraftChanged
		}
		d.Markdown = d.Markdown[:at] + p.After + d.Markdown[at+len(p.Before):]
		length := collab.QuoteStart(p.Before) - 1
		d.Changes = append(d.Changes, draftChange{d.Revision, start, start + length, collab.QuoteStart(p.After) - 1 - length})
		if len(d.Changes) > cardLimit {
			d.Changes = d.Changes[1:]
		}
	}
	if len(p.Comments) > 0 {
		if err := validatePendingComments(d.Events, p.Comments); err != nil {
			return err
		}
		reply := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: p.Summary, Settles: p.Comments}).PlainReply()
		d.Events, _, _, err = collab.MergeEvents(d.Events, []collab.Event{reply})
		if err != nil {
			return err
		}
		out.Settled = p.Comments
	}
	if err = d.store(tx, p.SpaceID); err != nil {
		return err
	}
	out.Revision = d.Revision
	return nil
}
