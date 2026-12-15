package backend

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

// Drafts and outstanding cards are private to this notebook. Neither is in
// the sync manifest, note index, timeline or path namespace.
var (
	drafts          = []byte("chat-drafts")
	reviews         = []byte("chat-reviews")
	selections      = []byte("chat-selections")
	errDraftChanged = errors.New("draft changed; reopen with mu_edit using the same space_id before continuing")
)

type card struct {
	Intent      string `json:"intent"`
	DisplayMode string `json:"displayMode"`
}

func newCard(intent, mode string) (card, error) {
	switch mode {
	case "", "inline", "fullscreen", "pip":
		return card{intent, cmp.Or(mode, "inline")}, nil
	default:
		return card{}, errors.New("expected inline, fullscreen or pip")
	}
}

func spaceTool(name, description string, meta mcp.Meta) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: description + " Optional display_mode requests inline (default), fullscreen or pip if the host supports it.", Meta: meta,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: name != "mu_edit", DestructiveHint: new(false), OpenWorldHint: new(false)}}
}

func textContent(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func (n *Notebook) addSpaces(s *mcp.Server, forward mcp.ToolHandler, meta mcp.Meta) {
	// Run all stateful operations (including snapshots) on the authenticated
	// notebook. The stdio bridge has no local database or draft cache.
	n.addEditor(s, forward, meta)
	n.addReview(s, forward, meta)
	n.addPicker(s, forward, meta)
	addTool(s, forward, spaceTool("mu_view", "Show a read-only reference in chat. Provide exactly one path, space_id or unsaved markdown. For a passage send an exact quote with its revision. Returns only the requested text (up to 128 KiB), without comments.", meta),
		func(_ context.Context, _ *mcp.CallToolRequest, in viewInput) (*mcp.CallToolResult, viewResult, error) {
			var out viewResult
			mode, err := newCard("view", in.DisplayMode)
			if err != nil {
				return nil, out, err
			}
			out.Intent = mode.Intent
			out.DisplayMode = mode.DisplayMode
			if in.Markdown != "" {
				if in.Path != "" || in.SpaceID != "" || in.Revision != "" || in.Quote != "" || in.QuoteStart != 0 {
					return nil, out, errors.New("markdown cannot be combined with another source or location")
				}
				out.Markdown = in.Markdown
			} else {
				err = n.db.View(func(tx *bolt.Tx) error {
					doc, err := source(tx, in.Path, in.SpaceID, in.Revision, true, false)
					if err != nil {
						return err
					}
					out.Path, out.SpaceID, out.Revision = in.Path, in.SpaceID, doc.Revision
					out.Markdown = doc.Markdown
					if in.Quote != "" || in.QuoteStart != 0 {
						at, err := excerptOffset(doc.Markdown, in.Quote, in.QuoteStart)
						if err != nil {
							return err
						}
						out.Markdown, out.QuoteStart = in.Quote, collab.QuoteStart(doc.Markdown[:at])
					}
					return nil
				})
				if err != nil {
					return nil, out, err
				}
			}
			if len(out.Markdown) > previewLimit {
				return nil, out, errors.New("preview up to 128 KiB at a time")
			}
			return textContent(out.Markdown), out, nil
		})
}

type viewInput struct {
	previewInput
	SpaceID string `json:"space_id,omitempty" jsonschema:"Temporary draft ID from mu_edit. Use instead of path."`
}

type viewResult struct {
	previewResult
	Intent  string `json:"intent"`
	SpaceID string `json:"spaceId,omitempty"`
}

type document struct {
	Markdown string         `json:"markdown"`
	Revision string         `json:"revision"`
	Events   []collab.Event `json:"events"`
}

// Obtain the text, revision and referenced comments from one snapshot.
func source(tx *bolt.Tx, path, id, revision string, body, comments bool) (document, error) {
	var doc document
	if (path == "") == (id == "") {
		return doc, errors.New("provide exactly one path or space_id")
	}
	if id != "" {
		d, err := readDraft(tx, id, revision)
		return d.document, err
	}
	if err := store.ValidateNotePath(path); err != nil {
		return doc, err
	}
	key := []byte(path)
	doc.Revision = string(tx.Bucket(revisions).Get(key))
	if doc.Revision == "" {
		return doc, fs.ErrNotExist
	}
	if revision != "" && revision != doc.Revision {
		return doc, errStale
	}
	// The picker may inspect many large notes. A whole-note choice
	// needs only a revision, never the contents or history.
	if body {
		doc.Markdown = string(tx.Bucket(notes).Get(key))
	}
	if comments {
		var err error
		doc.Events, err = readEvents(tx, key)
		if err != nil {
			return doc, err
		}
	}
	return doc, nil
}

const cardLimit = 256

// Opaque, notebook-local IDs bind confirmations to immutable reviewed data.
// Retain a bounded number of recent cards, even across process restarts.
// Eviction fails closed and never removes an underlying draft or note.
func rememberCard(bucket *bolt.Bucket, value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	seq, err := bucket.NextSequence()
	if err != nil {
		return "", err
	}
	id := fmt.Sprintf("%016x-%s", seq, rand.Text())
	if seq > cardLimit {
		cutoff := fmt.Sprintf("%016x-", seq-cardLimit+1)
		cur := bucket.Cursor()
		for k, _ := cur.First(); k != nil && string(k) < cutoff; k, _ = cur.First() {
			if err := cur.Delete(); err != nil {
				return "", err
			}
		}
	}
	return id, bucket.Put([]byte(id), raw)
}

func recallCard(bucket *bolt.Bucket, id string, out any) error {
	raw := bucket.Get([]byte(id))
	if raw == nil {
		return errors.New("unknown, expired or already used card; request a fresh one")
	}
	return json.Unmarshal(raw, out)
}
