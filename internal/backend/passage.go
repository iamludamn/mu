package backend

import (
	"context"
	"errors"
	"io/fs"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

// The app sends the reviewed range, never a replacement document.
type passageInput struct {
	Path       string `json:"path"`
	Revision   string `json:"revision"`
	Before     string `json:"before"`
	QuoteStart int    `json:"quoteStart"`
}

type acceptInput struct {
	passageInput
	After   string `json:"after"`
	Summary string `json:"summary"`
}

func (n *Notebook) addPassageTools(s *mcp.Server, forward mcp.ToolHandler) {
	addTool(s, forward, appTool("mu_accept_edit", "Apply one explicitly accepted Mu passage edit.", false), func(_ context.Context, _ *mcp.CallToolRequest, in acceptInput) (*mcp.CallToolResult, revisionResult, error) {
		out, err := n.acceptPassage(in)
		return nil, out, err
	})
	addTool(s, forward, appTool("mu_reveal_quote", "Locate an excerpt in a visible Mu web reader.", false), func(ctx context.Context, _ *mcp.CallToolRequest, in passageInput) (*mcp.CallToolResult, revealResult, error) {
		out, err := n.reveal(ctx, in)
		return nil, out, err
	})
}

// Verify a continuous chain of accepted ranges, walking back from the current
// revision. A manual save, whole-document update, or trimmed snapshot breaks
// the chain. Never search other copies of the text to resolve a stale edit.
func (in passageInput) resolve(tx *bolt.Tx) (string, int, error) {
	if err := store.ValidateNotePath(in.Path); err != nil {
		return "", 0, err
	}
	if in.QuoteStart < 1 || in.Revision == "" || in.Before == "" || len(in.Before) > previewLimit {
		return "", 0, collab.ErrEvent
	}
	key := []byte(in.Path)
	rev := string(tx.Bucket(revisions).Get(key))
	if rev == "" {
		return "", 0, fs.ErrNotExist
	}
	current := string(tx.Bucket(notes).Get(key))
	var changes []collab.Event
	base := current
	if rev != in.Revision {
		items, err := readEvents(tx, key)
		if err != nil {
			return "", 0, err
		}
		for i := len(items) - 1; i >= 0 && rev != in.Revision; i-- {
			e := items[i]
			if e.Kind != collab.KindUpdate {
				continue
			}
			if e.Edit == nil || e.After != base || e.Before == "" {
				return "", 0, errStale
			}
			changes = append(changes, e)
			base = e.Before
			rev = cloud.Revision(base)
		}
		if rev != in.Revision {
			return "", 0, errStale
		}
	}
	at, err := excerptOffset(base, in.Before, in.QuoteStart)
	if err != nil {
		return "", 0, err
	}
	for i := len(changes) - 1; i >= 0; i-- {
		e := changes[i]
		start, end := e.Edit.From, e.Edit.To
		delta := len(e.After) - len(e.Before)
		// Timeline events can also arrive from a sync client. Check the
		// unchanged prefix and suffix before using any stored offsets.
		if start < 0 || end <= start || end > len(e.Before) || end+delta < start ||
			e.Before[:start] != e.After[:start] || e.Before[end:] != e.After[end+delta:] {
			return "", 0, errStale
		}
		if end <= at {
			at += delta
		} else if start < at+len(in.Before) {
			return "", 0, errStale
		}
	}
	if at < 0 || at+len(in.Before) > len(current) || current[at:at+len(in.Before)] != in.Before {
		return "", 0, errStale
	}
	return current, at, nil
}

func (n *Notebook) acceptPassage(in acceptInput) (revisionResult, error) {
	var out revisionResult
	summary := collab.NormalizeSummary(in.Summary)
	if summary == "" || in.Before == in.After || len(in.After) > previewLimit {
		return out, errors.New("invalid passage edit")
	}
	err := n.db.Update(func(tx *bolt.Tx) error {
		current, at, err := in.resolve(tx)
		if err != nil {
			return err
		}
		end := at + len(in.Before)
		next := current[:at] + in.After + current[end:]
		if len(next) > cloud.MaxNoteBytes {
			return errSize
		}
		out, err = saveRevision(tx, []byte(in.Path), next, &summary, &collab.EditRange{From: at, To: end})
		return err
	})
	return out, err
}
