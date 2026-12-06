package collab

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestStoreMergesFlatTimeline(t *testing.T) {
	file := filepath.Join(t.TempDir(), "collab.db")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	const path = "draft.md"
	start := time.Now().UTC()
	user := Event{ID: "user", Kind: KindComment, Author: AuthorUser, Quote: "quote", Body: "revise?", CreatedAt: start}
	if ev, err := s.Append(path, user); err != nil || ev.Addressed {
		t.Fatalf("append: %+v %v", ev, err)
	}
	agent := Event{ID: "agent", Kind: KindComment, Author: AuthorAgent, Body: "done", CreatedAt: start}
	if changed, err := s.Merge(path, []Event{agent, user}); err != nil || !changed {
		t.Fatalf("merge: %t %v", changed, err)
	}
	if changed, err := s.Merge(path, []Event{user, agent}); err != nil || changed {
		t.Fatalf("repeated merge: %t %v", changed, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evs, err := s.Events(path)
	if err != nil || len(evs) != 2 || evs[0].ID != agent.ID || !evs[1].Addressed {
		t.Fatalf("timeline: %+v %v", evs, err)
	}
	pending, err := s.PendingPush(path)
	if err != nil || len(pending) != 1 || pending[0].ID != user.ID || !pending[0].Addressed {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if err := s.MarkPushed(path, []string{user.ID}); err != nil {
		t.Fatal(err)
	}
	if ev, err := s.Append(path, user); err != nil || !ev.Addressed {
		t.Fatalf("duplicate append: %+v %v", ev, err)
	}
	if pending, err := s.PendingPush(path); err != nil || len(pending) != 0 {
		t.Fatalf("after acknowledgment: %+v %v", pending, err)
	}
	future := user
	future.ID, future.CreatedAt = "future", start.Add(time.Second)
	if ev, err := s.Append(path, future); err != nil || ev.Addressed {
		t.Fatalf("unanswered: %+v %v", ev, err)
	}
	update := Event{Kind: KindUpdate, Author: AuthorAgent, Before: "a", After: "b", CreatedAt: start.Add(2 * time.Second)}
	if _, err := s.Append(path, update); err != nil {
		t.Fatal(err)
	}
	if evs, err := s.Events(path); err != nil || len(evs) != 4 || !evs[2].Addressed || evs[3].Kind != KindUpdate {
		t.Fatalf("after update: %+v %v", evs, err)
	}
}

func TestUserUpdateAndPathMigration(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "collab.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const path = "drafts/nested/a.md"
	if _, recorded, err := s.RecordUserUpdate(path, "same", "same", ""); err != nil || recorded {
		t.Fatalf("unchanged: %t %v", recorded, err)
	}
	ev, recorded, err := s.RecordUserUpdate(path, "before", "after", " ")
	if err != nil || !recorded || ev.Kind != KindUpdate || ev.Author != AuthorUser ||
		ev.Summary != DefaultSummary || ev.Before != "before" || ev.After != "after" {
		t.Fatalf("record: %+v %t %v", ev, recorded, err)
	}
	if err := s.Rename(path, "drafts/nested/b.md"); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("drafts", "archive"); err != nil {
		t.Fatal(err)
	}
	if pending, err := s.PendingPush("archive/nested/b.md"); err != nil || len(pending) != 1 || pending[0].ID != ev.ID {
		t.Fatalf("renamed: %+v %v", pending, err)
	}
	if err := s.Delete("archive"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, "drafts/nested/b.md", "archive/nested/b.md"} {
		if events, err := s.Events(name); err != nil || len(events) != 0 {
			t.Fatalf("old path %s: %+v %v", name, events, err)
		}
	}
}

func TestNormalizeSummary(t *testing.T) {
	got := NormalizeSummary("  收紧\n  开篇\t\u2003" + strings.Repeat("措", 70))
	want := "收紧 开篇 " + strings.Repeat("措", 54)
	if got != want || utf8.RuneCountInString(got) != SummaryMaxRunes {
		t.Fatalf("summary: %q", got)
	}
}

func TestTrimSnapshotsRetainsPendingUpdatesAndEventIDs(t *testing.T) {
	events := make([]Event, 202)
	for i := range events {
		events[i] = New(Event{Kind: KindUpdate, Author: AuthorUser, Before: "before", After: "after"})
	}
	first, second := events[0].ID, events[1].ID
	if changed := TrimSnapshots(events, map[string]bool{first: true}); !changed {
		t.Fatal("expected compaction")
	}
	if events[0].Before != "before" || events[1].Before != "" || events[1].After != "" ||
		events[1].ID != second || events[1].Summary != DefaultSummary || events[2].Before != "before" {
		t.Fatalf("old and recent updates: %+v", events[:3])
	}
}
