package backend

import (
	"context"
	"io/fs"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

type appSaveInput struct {
	Path     string `json:"path"`
	Revision string `json:"revision,omitempty"`
	Content  string `json:"content"`
}

type appCommentInput struct {
	Path       string `json:"path"`
	Revision   string `json:"revision"`
	Body       string `json:"body"`
	Quote      string `json:"quote"`
	QuoteStart int    `json:"quoteStart,omitempty"`
	ID         string `json:"id,omitempty"`
	Version    uint64 `json:"version,omitempty"`
}

func appTool(name, description string, readOnly bool) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: description,
		Meta:        mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, OpenWorldHint: new(false)}}
}

// App visibility is a host routing hint, not an authorization boundary.
// These handlers use the same authenticated notebook and validation as sync.
func (n *Notebook) addAppTools(s *mcp.Server, forward mcp.ToolHandler) {
	n.addPassageTools(s, forward)
	addTool(s, forward, appTool("mu_save", "Save a reader's manual edits from the Mu editor. Omit revision only for a new note.", false), func(_ context.Context, _ *mcp.CallToolRequest, in appSaveInput) (*mcp.CallToolResult, revisionResult, error) {
		// Manual editing must not create an Agent update in the timeline.
		rev, err := n.change(in.Path, in.Revision, &in.Content)
		return nil, revisionResult{Revision: rev}, err
	})
	addTool(s, forward, appTool("mu_activity", "Show the reader collaboration history without marking comments read.", true), func(_ context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, eventList, error) {
		var out eventList
		if err := store.ValidateNotePath(in.Path); err != nil {
			return nil, out, err
		}
		err := n.db.View(func(tx *bolt.Tx) error {
			key := []byte(in.Path)
			if tx.Bucket(revisions).Get(key) == nil {
				return fs.ErrNotExist
			}
			items, err := readEvents(tx, key)
			out.Events = items
			return err
		})
		// Do not duplicate the potentially large snapshots in text content.
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Mu activity"}}}, out, err
	})
	addTool(s, forward, appTool("mu_comment", "Submit or edit the reader's selected passage comment in Mu.", false), func(_ context.Context, _ *mcp.CallToolRequest, in appCommentInput) (*mcp.CallToolResult, commentResult, error) {
		ev, err := n.appComment(in)
		return nil, commentResult{ev}, err
	})
}

func (n *Notebook) appComment(in appCommentInput) (collab.Event, error) {
	var out collab.Event
	if err := store.ValidateNotePath(in.Path); err != nil {
		return out, err
	}
	if len(in.Body)+len(in.Quote) > cloud.MaxNoteBytes {
		return out, errSize
	}
	err := n.db.Update(func(tx *bolt.Tx) error {
		key := []byte(in.Path)
		if in.Revision == "" || string(tx.Bucket(revisions).Get(key)) != in.Revision {
			return errStale
		}
		if in.QuoteStart > 0 {
			raw := string(tx.Bucket(notes).Get(key))
			// CodeMirror uses LF positions. A whole HTML block retains raw line endings.
			if _, err := excerptOffset(raw, in.Quote, in.QuoteStart); err != nil {
				lf := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(raw)
				if _, err := excerptOffset(lf, in.Quote, in.QuoteStart); err != nil {
					return err
				}
			}
		}
		items, err := readEvents(tx, key)
		if err != nil {
			return err
		}
		ev, changed, err := collab.PrepareComment(items, collab.Event{
			ID: in.ID, Version: in.Version, Body: in.Body, Quote: in.Quote, QuoteStart: in.QuoteStart,
		})
		if err != nil {
			return err
		}
		if changed {
			if _, err = appendEvents(tx, key, []collab.Event{ev}); err != nil {
				return err
			}
		}
		ev.BaseVersion = 0
		out = ev
		return nil
	})
	return out, err
}
