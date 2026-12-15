// Package collab stores flat, chronological collaboration events separately from Markdown.
package collab

import (
	"cmp"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

type EventKind string

const (
	KindComment EventKind = "comment"
	KindUpdate  EventKind = "update"
)

type Author string

const (
	AuthorUser  Author = "user"
	AuthorAgent Author = "agent"
)

type CommentRef struct {
	ID      string `json:"id"`
	Version uint64 `json:"version" jsonschema:"Comment version from get_timeline. Use 0 when absent."`
}

// EditRange records the exact byte interval replaced in an update's Before snapshot.
type EditRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

type Event struct {
	Edit      *EditRange `json:"edit,omitempty"`
	ID        string     `json:"id"`
	Kind      EventKind  `json:"kind"`
	Author    Author     `json:"author"`
	Quote     string     `json:"quote,omitempty"`
	Body      string     `json:"body,omitempty"`
	PlainText bool       `json:"plainText,omitempty"`
	Summary   string     `json:"summary,omitempty"`
	Before    string     `json:"before,omitempty"`
	After     string     `json:"after,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	Reverted  bool       `json:"reverted,omitempty"`
	// QuoteStart is one-based in UTF-16 code units, shared with CodeMirror.
	// Zero denotes a legacy quote without a recorded position.
	QuoteStart  int    `json:"quoteStart,omitempty"`
	Read        bool   `json:"read,omitempty"`
	ReplyTo     string `json:"replyTo,omitempty"`
	Version     uint64 `json:"version,omitempty"`
	BaseVersion uint64 `json:"baseVersion,omitempty"`
	Addressed   bool   `json:"addressed,omitempty"`
	// Settles links one Agent summary to the exact user comment versions it handled.
	Settles []CommentRef `json:"settles,omitempty"`
}

const SummaryMaxRunes = 60
const DefaultSummary = "更新了正文"

func NormalizeSummary(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	count := 0
	for i := range s {
		if count == SummaryMaxRunes {
			return strings.TrimSpace(s[:i])
		}
		count++
	}
	return s
}

var ErrEvent = errors.New("invalid collaboration event")

// New fills the identity, timestamp and defaults of a locally created event.
func New(ev Event) Event {
	if ev.ID == "" {
		ev.ID = rand.Text()
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	return ev.normalized()
}

func (ev Event) OpenComment() bool {
	return ev.Kind == KindComment && ev.Author == AuthorUser && !ev.Read && !ev.Addressed
}

func QuoteStart(prefix string) int {
	pos := 1
	for _, r := range prefix {
		pos += utf16.RuneLen(r)
	}
	return pos
}

// QuoteOffset returns a byte index. Never guess between repeated quotes.
func (ev Event) QuoteOffset(text string) int {
	if ev.Quote == "" {
		return -1
	}
	if ev.QuoteStart > 0 {
		pos := 1
		for i, r := range text {
			if pos >= ev.QuoteStart {
				if pos == ev.QuoteStart && strings.HasPrefix(text[i:], ev.Quote) {
					return i
				}
				break
			}
			pos += utf16.RuneLen(r)
		}
	}
	at := strings.Index(text, ev.Quote)
	if at >= 0 && at == strings.LastIndex(text, ev.Quote) {
		return at
	}
	return -1
}

func (ev Event) normalized() Event {
	if ev.Kind != KindComment || ev.Author != AuthorUser {
		ev.QuoteStart, ev.Read, ev.Version, ev.BaseVersion = 0, false, 0, 0
	}
	if ev.Kind != KindComment || ev.Author != AuthorAgent {
		ev.ReplyTo, ev.Settles = "", nil
	}
	if ev.Kind != KindUpdate || ev.Author != AuthorAgent {
		ev.Reverted = false
		ev.Edit = nil
	}
	if ev.Kind == KindUpdate {
		ev.Summary = NormalizeSummary(ev.Summary)
		if ev.Summary == "" {
			ev.Summary = DefaultSummary
		}
		ev.Quote, ev.Body, ev.Addressed = "", "", false
	} else if ev.Kind == KindComment {
		ev.Summary, ev.Before, ev.After = "", "", ""
		if ev.Author != AuthorUser {
			ev.Addressed = false
		}
	}
	return ev
}

func (ev Event) valid() bool {
	return strings.TrimSpace(ev.ID) != "" && !ev.CreatedAt.IsZero() &&
		(ev.Author == AuthorUser || ev.Author == AuthorAgent) &&
		(ev.Kind == KindUpdate || ev.Kind == KindComment && strings.TrimSpace(ev.Body) != "")
}

// MergeEvents returns an independent canonical timeline and the newly inserted events.
func MergeEvents(existing, incoming []Event) (merged, added []Event, changed bool, err error) {
	merged = make([]Event, len(existing), len(existing)+len(incoming))
	copy(merged, existing)
	index := make(map[string]int, cap(merged))
	for i, ev := range merged {
		index[ev.ID] = i
	}
	for _, ev := range incoming {
		if !ev.valid() {
			return nil, nil, false, ErrEvent
		}
		ev = ev.normalized()
		ev.Settles = slices.Clone(ev.Settles)
		if i, ok := index[ev.ID]; ok {
			old := &merged[i]
			if old.Kind == KindComment && old.Author == AuthorUser && ev.Kind == old.Kind && ev.Author == old.Author {
				if ev.Version > old.Version && old.OpenComment() && ev.Quote == old.Quote {
					old.Body, old.QuoteStart, old.Version, changed = ev.Body, ev.QuoteStart, ev.Version, true
				}
				if ev.Read && !old.Read {
					old.Read, changed = true, true
				}
				if ev.Addressed && !old.Addressed {
					old.Addressed, changed = true, true
				}
			}
			continue
		}
		index[ev.ID] = len(merged)
		merged = append(merged, ev)
		added = append(added, ev)
		changed = true
	}
	if !changed {
		return merged, added, false, nil
	}
	for _, reply := range added {
		targets := reply.Settles
		if reply.ReplyTo != "" {
			if len(targets) != 0 {
				return nil, nil, false, ErrEvent
			}
			targets = []CommentRef{{ID: reply.ReplyTo}}
		}
		for _, ref := range targets {
			i, ok := index[ref.ID]
			if !ok || merged[i].Kind != KindComment || merged[i].Author != AuthorUser {
				return nil, nil, false, ErrEvent
			}
			if len(reply.Settles) > 0 && merged[i].Version != ref.Version {
				return nil, nil, false, ErrEvent
			}
			merged[i].Addressed = true
		}
	}
	slices.SortFunc(merged, func(a, b Event) int {
		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return merged, added, true, nil
}

// TrimSnapshots bounds retained undo content while keeping event IDs, summaries
// and addressing history. Unacknowledged updates retain their full snapshots.
func TrimSnapshots(events []Event, pending map[string]bool) bool {
	const maxUpdates = 200
	const maxBytes = 64 << 20
	var count, size int
	changed := false
	for i := len(events) - 1; i >= 0; i-- {
		ev := &events[i]
		if ev.Kind != KindUpdate || ev.Before == "" && ev.After == "" {
			continue
		}
		if count == maxUpdates || size+len(ev.Before)+len(ev.After) > maxBytes {
			if !pending[ev.ID] {
				ev.Before, ev.After, ev.Edit, changed = "", "", nil, true
			}
			continue
		}
		count++
		size += len(ev.Before) + len(ev.After)
	}
	return changed
}
