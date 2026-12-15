package backend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

type draft struct {
	document
	Changes []draftChange `json:"changes,omitempty"`
}

func readDraft(tx *bolt.Tx, id, revision string) (draft, error) {
	var d draft
	raw := tx.Bucket(drafts).Get([]byte(id))
	if raw == nil {
		return d, errors.New("unknown space_id in this notebook")
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, err
	}
	if revision != "" && d.Revision != revision {
		return d, errDraftChanged
	}
	return d, nil
}

func (d *draft) store(tx *bolt.Tx, id string) error {
	if len(d.Markdown) > previewLimit {
		return errors.New("draft exceeds 128 KiB")
	}
	// An edit followed by undo must still invalidate outstanding writes.
	d.Revision = rand.Text()
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if len(raw) > 2<<20 {
		return errors.New("draft and comments exceed 2 MiB")
	}
	return tx.Bucket(drafts).Put([]byte(id), raw)
}

type editInput struct {
	DisplayMode string              `json:"display_mode,omitempty"`
	SpaceID     string              `json:"space_id,omitempty" jsonschema:"Reopen this draft at its latest revision. Omit markdown."`
	Revision    string              `json:"revision,omitempty" jsonschema:"Optionally require this exact revision when reopening."`
	Markdown    *string             `json:"markdown,omitempty" jsonschema:"Initial Markdown for a new temporary draft, up to 128 KiB. Empty string starts blank."`
	Comments    []collab.CommentRef `json:"comments,omitempty" jsonschema:"Only include pending comments explicitly handed over by the reader, by id and version. Defaults to none."`
}

type editResult struct {
	card
	SpaceID string `json:"spaceId"`
	document
}

type spaceReadInput struct {
	SpaceID       string `json:"spaceId"`
	KnownRevision string `json:"knownRevision,omitempty"`
}

type spaceVersion struct {
	SpaceID  string `json:"spaceId"`
	Revision string `json:"revision"`
}

type spaceSaveInput struct {
	spaceVersion
	Markdown string `json:"markdown"`
}

type spaceCommentInput struct {
	spaceVersion
	ID         string `json:"id,omitempty"`
	Version    uint64 `json:"version,omitempty"`
	Body       string `json:"body"`
	Quote      string `json:"quote"`
	QuoteStart int    `json:"quoteStart"`
}

type spaceCommentResult struct {
	Revision string `json:"revision"`
	commentResult
}

type publishInput struct {
	spaceVersion
	Path      string `json:"path"`
	Confirmed bool   `json:"confirmed"`
}

type publishResult struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
}

func (n *Notebook) editSpace(in editInput) (editResult, error) {
	var out editResult
	mode, err := newCard("edit", in.DisplayMode)
	if err != nil {
		return out, err
	}
	out.card = mode
	if in.SpaceID == "" {
		if in.Markdown == nil || in.Revision != "" || len(in.Comments) > 0 {
			return out, errors.New("provide only initial markdown when creating a draft")
		}
		d := draft{document: document{Markdown: *in.Markdown, Events: []collab.Event{}}}
		out.SpaceID = rand.Text()
		err = n.db.Update(func(tx *bolt.Tx) error { return d.store(tx, out.SpaceID) })
		out.document = d.document
		return out, err
	}
	if in.Markdown != nil {
		return out, errors.New("reopen without markdown; use mu_propose to review an edit")
	}
	refs, err := uniqueCommentRefs(in.Comments)
	if err != nil {
		return out, err
	}
	err = n.db.View(func(tx *bolt.Tx) error {
		d, err := readDraft(tx, in.SpaceID, in.Revision)
		if err != nil {
			return err
		}
		if err := validatePendingComments(d.Events, refs); err != nil {
			return err
		}
		out.SpaceID = in.SpaceID
		out.document = d.document
		// The app retrieves its own timeline privately. Reopening the editor
		// must not hand over unrelated or unsubmitted comments to the model.
		out.Events = []collab.Event{}
		wanted := map[string]bool{}
		for _, r := range refs {
			wanted[r.ID] = true
		}
		for _, e := range d.Events {
			if wanted[e.ID] {
				out.Events = append(out.Events, e)
			}
		}
		return nil
	})
	return out, err
}

// A manual save or comment ends any chain of independently accepted edits.
func (n *Notebook) changeDraft(v spaceVersion, edit func(*draft) (bool, error)) (editResult, error) {
	var out editResult
	if v.Revision == "" {
		return out, errDraftChanged
	}
	err := n.db.Update(func(tx *bolt.Tx) error {
		d, err := readDraft(tx, v.SpaceID, v.Revision)
		if err != nil {
			return err
		}
		changed, err := edit(&d)
		if err != nil {
			return err
		}
		if changed {
			d.Changes = nil
			if err = d.store(tx, v.SpaceID); err != nil {
				return err
			}
		}
		out = editResult{card{"edit", "inline"}, v.SpaceID, d.document}
		return nil
	})
	return out, err
}

func (n *Notebook) addEditor(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	addTool(s, forward, spaceTool("mu_edit", "Invite the reader to co-write a temporary document outside the note library. Supply markdown once to start or space_id alone to resume the latest version. Reuse that ID across turns. Wait for explicit handoff. For changes use mu_propose. Never publish automatically.", meta),
		func(_ context.Context, _ *mcp.CallToolRequest, in editInput) (*mcp.CallToolResult, editResult, error) {
			out, err := n.editSpace(in)
			if err != nil {
				return nil, out, err
			}
			text := fmt.Sprintf("Temporary draft (not a note). space_id=%s revision=%s\n%s", out.SpaceID, out.Revision, out.Markdown)
			if len(out.Events) > 0 {
				raw, _ := json.Marshal(out.Events)
				text += "\nSelected comments: " + string(raw)
			}
			return textContent(text), out, nil
		})
	addTool(s, forward, appTool("mu_space_read", "Refresh a draft and its comments inside the editor.", true),
		func(_ context.Context, _ *mcp.CallToolRequest, in spaceReadInput) (*mcp.CallToolResult, any, error) {
			var out any
			err := n.db.View(func(tx *bolt.Tx) error {
				d, err := readDraft(tx, in.SpaceID, "")
				if err != nil {
					return err
				}
				if in.KnownRevision == d.Revision {
					out = map[string]any{"spaceId": in.SpaceID, "revision": d.Revision, "unchanged": true}
				} else {
					out = editResult{card{"edit", "inline"}, in.SpaceID, d.document}
				}
				return nil
			})
			return textContent("Mu draft"), out, err
		})
	addTool(s, forward, appTool("mu_space_save", "Save the reader's manual edits to a temporary draft only.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, in spaceSaveInput) (*mcp.CallToolResult, editResult, error) {
			out, err := n.changeDraft(in.spaceVersion, func(d *draft) (bool, error) {
				changed := d.Markdown != in.Markdown
				d.Markdown = in.Markdown
				return changed, nil
			})
			return textContent("Mu draft"), out, err
		})
	addTool(s, forward, appTool("mu_space_comment", "Add or edit a reader comment on an exact draft passage.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, in spaceCommentInput) (*mcp.CallToolResult, spaceCommentResult, error) {
			var out spaceCommentResult
			draftResult, err := n.changeDraft(in.spaceVersion, func(d *draft) (bool, error) {
				if in.QuoteStart < 1 || len(in.Body) > previewLimit || (in.ID == "" && in.Version != 0) {
					return false, collab.ErrEvent
				}
				if _, err := excerptOffset(d.Markdown, in.Quote, in.QuoteStart); err != nil {
					return false, err
				}
				ev, changed, err := collab.PrepareComment(d.Events, collab.Event{ID: in.ID, Version: in.Version, Body: in.Body, Quote: in.Quote, QuoteStart: in.QuoteStart})
				if err != nil {
					return false, err
				}
				ev.BaseVersion = 0
				out.Event = ev
				if changed {
					d.Events, _, _, err = collab.MergeEvents(d.Events, []collab.Event{ev})
				}
				return changed, err
			})
			out.Revision = draftResult.Revision
			return nil, out, err
		})
	addTool(s, forward, appTool("mu_space_publish", "Only on the reader's explicit Save to Mu confirmation, copy this exact draft revision to a new note.", false),
		func(_ context.Context, _ *mcp.CallToolRequest, in publishInput) (*mcp.CallToolResult, publishResult, error) {
			var out publishResult
			if !in.Confirmed || in.Revision == "" {
				return nil, out, errors.New("confirm the draft revision and new note path")
			}
			if err := store.ValidateNewNotePath(in.Path); err != nil {
				return nil, out, err
			}
			err := n.db.Update(func(tx *bolt.Tx) error {
				d, err := readDraft(tx, in.SpaceID, in.Revision)
				if err != nil {
					return err
				}
				index := tx.Bucket(revisions)
				key := []byte(in.Path)
				if index.Get(key) != nil {
					return errors.New("note already exists; choose a new path")
				}
				if err = checkNewPath(index, in.Path); err != nil {
					return err
				}
				r, err := saveRevision(tx, key, d.Markdown, nil, nil)
				out = publishResult{in.Path, r.Revision}
				return err
			})
			return nil, out, err
		})
}
