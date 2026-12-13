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
	agent := Event{ID: "agent", Kind: KindComment, Author: AuthorAgent, Body: "done", ReplyTo: user.ID, CreatedAt: start}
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
	if evs, err := s.Events(path); err != nil || len(evs) != 4 || !evs[2].OpenComment() || evs[3].Kind != KindUpdate {
		t.Fatalf("after update: %+v %v", evs, err)
	}
}

func TestRevertedUpdatePersistsThroughSyncAndPathMigration(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "collab.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const path = "drafts/nested/a.md"
	ev := New(Event{Kind: KindUpdate, Author: AuthorAgent, Before: "before", After: "after"})
	if changed, err := s.Merge(path, []Event{ev}); err != nil || !changed {
		t.Fatalf("pull update: %t %v", changed, err)
	}
	if err := s.SetReverted(path, ev.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MergeSynced(path, "workspace", "rev", []Event{ev}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(path, "drafts/nested/b.md"); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("drafts", "archive"); err != nil {
		t.Fatal(err)
	}
	const renamed = "archive/nested/b.md"
	if pending, err := s.PendingPush(renamed); err != nil || len(pending) != 0 {
		t.Fatalf("reverted status queued for sync: %+v %v", pending, err)
	}
	if events, err := s.Events(renamed); err != nil || len(events) != 1 || events[0].ID != ev.ID || !events[0].Reverted {
		t.Fatalf("renamed: %+v %v", events, err)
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

func TestCommentVersionSurvivesRestartAndEarlierAck(t *testing.T) {
	const path = "note.md"
	file := filepath.Join(t.TempDir(), "events.db")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := s.SaveComment(path, Event{QuoteStart: 1, Quote: "text", Body: "one"})
	if err != nil {
		t.Fatal(err)
	}
	original := ev
	ev.Body = "two"
	edit, err := s.SaveComment(path, ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.Body = "stale"
	if _, err := s.SaveComment(path, ev); err != ErrCommentChanged {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := s.MergeSynced(path, "workspace", "rev", []Event{original}, []Event{original}); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pending, err := s.PendingPush(path)
	if err != nil || len(pending) != 1 || pending[0].ID != edit.ID || pending[0].Body != "two" || pending[0].Version != 1 {
		t.Fatalf("lost pending edit: %+v %v", pending, err)
	}
}

func TestQuotePositions(t *testing.T) {
	legacy := Event{Quote: "词"}
	if legacy.QuoteOffset("词 词") != -1 || legacy.QuoteOffset("😀词") != len("😀") {
		t.Fatal("ambiguous legacy quote")
	}
	anchored := Event{Quote: "词", QuoteStart: 4}
	if anchored.QuoteOffset("词😀词") != len("词😀") {
		t.Fatal("wrong UTF-16 offset")
	}
}
