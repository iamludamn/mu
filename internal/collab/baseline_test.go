package collab

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRecordExternalUpdateAndCoalescing(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "collab.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	const note = "plan.md"
	const v0 = "# 计划\n\n## 背景\n初稿。\n"
	const v1 = "# 计划\n\n## 背景\n初稿修改一。\n"
	const v2 = "# 计划\n\n## 背景\n初稿修改二。\n新增细节。\n"
	const vHuman = "# 计划\n\n## 背景\n人工补充。\n新增细节。\n"
	const v3 = "# 计划\n\n## 背景\n人工补充。\nAI 再次润色。\n"

	if err := s.SeedBaselines(map[string]string{note: v0}); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	// Unchanged disk content produces no event.
	if _, ok, err := s.recordExternalUpdateAt(note, v0, t0, DefaultCoalesceWindow, ""); err != nil || ok {
		t.Fatalf("unchanged: ok=%v err=%v", ok, err)
	}

	// User leaves a comment before AI edits via FS.
	if _, err := s.Append(note, Event{Kind: KindComment, Author: AuthorUser, Quote: "初稿。", Body: "请展开", CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}

	// First FS edit creates an AuthorAgent update and marks prior comment addressed.
	ev1, ok, err := s.recordExternalUpdateAt(note, v1, t0.Add(2*time.Second), DefaultCoalesceWindow, "")
	if err != nil || !ok {
		t.Fatalf("first edit: ok=%v err=%v", ok, err)
	}
	if ev1.Author != AuthorAgent || ev1.Kind != KindUpdate || ev1.Before != v0 || ev1.After != v1 {
		t.Fatalf("unexpected ev1: %+v", ev1)
	}
	if ev1.Summary != DefaultSummary {
		t.Fatalf("expected default summary %q, got %q", DefaultSummary, ev1.Summary)
	}

	// Second FS edit within coalesce window merges into the same pending event.
	ev2, ok, err := s.recordExternalUpdateAt(note, v2, t0.Add(6*time.Second), DefaultCoalesceWindow, "")
	if err != nil || !ok {
		t.Fatalf("second edit: ok=%v err=%v", ok, err)
	}
	if ev2.ID != ev1.ID || ev2.Before != v0 || ev2.After != v2 {
		t.Fatalf("expected coalesced event (%s: v0->v2), got %+v", ev1.ID, ev2)
	}
	events, err := s.Events(note)
	if err != nil || len(events) != 2 {
		t.Fatalf("expected 2 events (comment + coalesced update), got %+v %v", events, err)
	}
	if !events[0].Addressed {
		t.Fatalf("expected user comment to be addressed: %+v", events[0])
	}

	// Human edit via SetBaseline breaks coalescing so the next AI edit starts a new event.
	if err := s.SetBaseline(note, vHuman); err != nil {
		t.Fatal(err)
	}
	ev3, ok, err := s.recordExternalUpdateAt(note, v3, t0.Add(10*time.Second), DefaultCoalesceWindow, "")
	if err != nil || !ok {
		t.Fatalf("third edit: ok=%v err=%v", ok, err)
	}
	if ev3.ID == ev1.ID || ev3.Before != vHuman || ev3.After != v3 {
		t.Fatalf("human edit must break coalescing: got %+v", ev3)
	}

	// Frozen event (currently open in diff review) must not be mutated in place.
	const v4 = v3 + "追加一行。\n"
	ev4, ok, err := s.recordExternalUpdateAt(note, v4, t0.Add(12*time.Second), DefaultCoalesceWindow, ev3.ID)
	if err != nil || !ok {
		t.Fatalf("fourth edit: ok=%v err=%v", ok, err)
	}
	if ev4.ID == ev3.ID || ev4.Before != v3 || ev4.After != v4 {
		t.Fatalf("frozen event must not coalesce: got %+v", ev4)
	}

	// Once pushed (acknowledged by MergeSynced), a subsequent edit must not mutate in place.
	all, _ := s.Events(note)
	if _, err := s.MergeSynced(note, "ws", "rev1", all, []Event{ev4}); err != nil {
		t.Fatal(err)
	}
	const v5 = v4 + "再追加。\n"
	ev5, ok, err := s.recordExternalUpdateAt(note, v5, t0.Add(14*time.Second), DefaultCoalesceWindow, "")
	if err != nil || !ok {
		t.Fatalf("fifth edit: ok=%v err=%v", ok, err)
	}
	if ev5.ID == ev4.ID {
		t.Fatalf("pushed event must not coalesce: got %+v", ev5)
	}

	// Brand-new file created via FS after seeding is recorded with Before == "".
	const fresh = "ai-new.md"
	const freshBody = "# AI 新建\n\n内容。\n"
	evNew, ok, err := s.recordExternalUpdateAt(fresh, freshBody, t0.Add(15*time.Second), DefaultCoalesceWindow, "")
	if err != nil || !ok {
		t.Fatalf("fresh note: ok=%v err=%v", ok, err)
	}
	if evNew.Before != "" || evNew.After != freshBody || evNew.Summary != DefaultSummary {
		t.Fatalf("unexpected fresh event: %+v", evNew)
	}

	// Rename moves baseline atomically so subsequent check sees no spurious diff.
	if err := s.Rename(fresh, "ai-renamed.md"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.recordExternalUpdateAt("ai-renamed.md", freshBody, t0.Add(16*time.Second), DefaultCoalesceWindow, ""); err != nil || ok {
		t.Fatalf("renamed note should keep baseline: ok=%v err=%v", ok, err)
	}
}
