// Package collab stores flat, chronological collaboration events separately from Markdown.
package collab

import (
	"cmp"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"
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

type Event struct {
	ID        string    `json:"id"`
	Kind      EventKind `json:"kind"`
	Author    Author    `json:"author"`
	Quote     string    `json:"quote,omitempty"`
	Body      string    `json:"body,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Before    string    `json:"before,omitempty"`
	After     string    `json:"after,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Reverted  bool      `json:"reverted,omitempty"`
	Addressed bool      `json:"addressed,omitempty"`
}

type WebhookBinding struct {
	URL       string    `json:"url"`
	Secret    string    `json:"secret,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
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

func (ev Event) normalized() Event {
	if ev.Kind != KindUpdate || ev.Author != AuthorAgent {
		ev.Reverted = false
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
		if i, ok := index[ev.ID]; ok {
			if old := &merged[i]; ev.Addressed && old.Author == AuthorUser && old.Kind == KindComment && !old.Addressed {
				old.Addressed, changed = true, true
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
	slices.SortFunc(merged, func(a, b Event) int {
		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	var latestAgent time.Time
	for i := len(merged) - 1; i >= 0; i-- {
		ev := &merged[i]
		if ev.Author == AuthorAgent {
			latestAgent = ev.CreatedAt
			break
		}
	}
	for i := range merged {
		ev := &merged[i]
		if ev.Kind == KindComment && ev.Author == AuthorUser && !ev.CreatedAt.After(latestAgent) {
			ev.Addressed = true
		}
	}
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
				ev.Before, ev.After, changed = "", "", true
			}
			continue
		}
		count++
		size += len(ev.Before) + len(ev.After)
	}
	return changed
}
