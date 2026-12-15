package backend

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPassageMapping(t *testing.T) {
	n, _, session := collabServer(t)
	const path = "散步.md"
	const prefix = "🌦\r\n"
	const text = prefix + "桥桥\r\n终点。"
	start := callCollab[revisionResult](t, session, "mu_save", appSaveInput{Path: path, Content: text})
	passage := func(head, before, after string) acceptInput {
		return acceptInput{passageInput: passageInput{Path: path, Revision: start.Revision, QuoteStart: collab.QuoteStart(head), Before: before}, After: after, Summary: "调整路线"}
	}
	a := passage(prefix, "桥", "老桥🌂")
	b := passage(prefix+"桥", "桥", "")
	c := passage(prefix+"桥桥\r\n", "终点", "书店")
	for _, in := range []acceptInput{b, a, c} {
		got := callCollab[revisionResult](t, session, "mu_accept_edit", in)
		if got.EventID == "" {
			t.Fatal("missing undo event")
		}
		if _, err := n.acceptPassage(in); !errors.Is(err, errStale) {
			t.Fatalf("repeated acceptance: %v", err)
		}
	}
	for _, in := range []acceptInput{passage(prefix, "桥桥", "石桥"), passage(prefix+"桥桥\r\n终", "点。", "店")} {
		if _, err := n.acceptPassage(in); !errors.Is(err, errStale) {
			t.Fatalf("overlap: %v", err)
		}
	}
	got, err := n.read(path)
	if err != nil || got.Content != prefix+"老桥🌂\r\n书店。" {
		t.Fatalf("mapped edits: %+v %v", got, err)
	}
	history := callCollab[eventList](t, session, "mu_activity", pathInput{Path: path})
	if len(history.Events) != 3 || history.Events[2].After != got.Content || history.Events[0].Before != text {
		t.Fatal("incorrect timeline")
	}
	_ = callCollab[revisionResult](t, session, "mu_save", appSaveInput{Path: path, Revision: got.Revision, Content: got.Content + "\n尾注"})
	if _, err := n.acceptPassage(passage(prefix+"桥桥\r\n终点", "。", "！")); !errors.Is(err, errStale) {
		t.Fatalf("manual edit: %v", err)
	}
}

func TestConcurrentPassagesOnLargeNote(t *testing.T) {
	n, _, s := collabServer(t)
	const path = "large.md"
	initial := "开头" + strings.Repeat("x", previewLimit) + "结尾"
	base := callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: path, Content: initial})
	var wg sync.WaitGroup
	for _, quote := range []string{"开头", "结尾"} {
		replace := "🌾" + quote
		p := callCollab[proposalResult](t, s, "propose_edit", proposalInput{Path: path, Revision: base.Revision, Summary: quote, Quote: quote, Replacement: &replace})
		if p.Before != quote || p.After != replace {
			t.Fatal("unexpected data outside passage")
		}
		wg.Go(func() {
			_, err := n.acceptPassage(acceptInput{passageInput: passageInput{Path: path, Revision: p.Revision, QuoteStart: p.QuoteStart, Before: p.Before}, After: p.After, Summary: p.Summary})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := n.read(path)
	if err != nil || got.Content != "🌾开头"+strings.Repeat("x", previewLimit)+"🌾结尾" {
		t.Fatal("lost concurrent edit", err)
	}
}

func TestRevealDoesNotGuess(t *testing.T) {
	a, b := make(chan cloud.Reveal, 1), make(chan cloud.Reveal, 1)
	h := revealHub{readers: map[chan cloud.Reveal]string{a: "one", b: "one"}}
	for _, key := range []string{"one", "two"} {
		if h.send(t.Context(), key, cloud.Reveal{ID: "a"}) || len(a)+len(b) > 0 {
			t.Fatal("ambiguous or unrelated reader received command")
		}
	}
	delete(h.readers, b)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if h.send(ctx, "one", cloud.Reveal{ID: "b"}) || len(h.acks) != 0 {
		t.Fatal("cancelled request reported as located")
	}
}

func TestPassageCommentSettlementSafety(t *testing.T) {
	n, _, s := collabServer(t)
	const path = "batch.md"
	const initial = "第一段原文。\n\n第二段原文。\n\n第三段原文。"
	base := callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: path, Content: initial})
	addComment := func(quote, body string) collab.Event {
		t.Helper()
		return callCollab[commentResult](t, s, "mu_comment", appCommentInput{
			Path: path, Revision: base.Revision, Quote: quote, QuoteStart: collab.QuoteStart(initial[:strings.Index(initial, quote)]), Body: body,
		}).Event
	}
	c1 := addComment("第一段原文。", "改成更简短")
	c2 := addComment("第二段原文。", "补充细节")
	c3 := addComment("第三段原文。", "先不交给助手")
	ref := func(ev collab.Event) collab.CommentRef { return collab.CommentRef{ID: ev.ID, Version: ev.Version} }

	// Whole-note propose_edit must reject comments refs.
	fullBody := "整篇替换"
	if res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "propose_edit", Arguments: proposalInput{
		Path: path, Revision: base.Revision, Summary: "整篇改", Content: &fullBody, Comments: []collab.CommentRef{ref(c1)},
	}}); err != nil || !res.IsError {
		t.Fatalf("whole-note proposal accepted comments: %+v %v", res, err)
	}
	// Duplicate or wrong version comment refs must be rejected by propose_edit.
	for _, bad := range [][]collab.CommentRef{
		{ref(c1), ref(c1)},
		{{ID: c1.ID, Version: 1}},
		{{ID: "missing", Version: 0}},
	} {
		rep := "第一段新版。"
		if res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "propose_edit", Arguments: proposalInput{
			Path: path, Revision: base.Revision, Summary: "改第一段", Quote: "第一段原文。", Replacement: &rep, Comments: bad,
		}}); err != nil || !res.IsError {
			t.Fatalf("invalid comment refs accepted: %+v %+v %v", bad, res, err)
		}
	}

	// Create two disjoint passage proposals from the same base revision; neither marks any comment read or addressed.
	rep1, rep2 := "第一段简短版。", "第二段细节版。"
	p1 := callCollab[proposalResult](t, s, "propose_edit", proposalInput{
		Path: path, Revision: base.Revision, Summary: "精简第一段", Quote: "第一段原文。", Replacement: &rep1, Comments: []collab.CommentRef{ref(c1)},
	})
	p2 := callCollab[proposalResult](t, s, "propose_edit", proposalInput{
		Path: path, Revision: base.Revision, Summary: "补充第二段", Quote: "第二段原文。", Replacement: &rep2, Comments: []collab.CommentRef{ref(c2)},
	})
	if !reflect.DeepEqual(p1.Comments, []collab.CommentRef{ref(c1)}) || !reflect.DeepEqual(p2.Comments, []collab.CommentRef{ref(c2)}) {
		t.Fatalf("proposal comments: %+v %+v", p1.Comments, p2.Comments)
	}
	activity := callCollab[eventList](t, s, "mu_activity", pathInput{Path: path}).Events
	for _, ev := range activity {
		if ev.Author == collab.AuthorUser && (ev.Read || ev.Addressed) {
			t.Fatalf("propose_edit mutated comment state: %+v", ev)
		}
	}

	// Accept p2 first: only c2 is settled; c1 and unselected c3 stay unread and open.
	acc2 := callCollab[acceptResult](t, s, "mu_accept_edit", acceptInput{
		passageInput: passageInput{Path: path, Revision: p2.Revision, QuoteStart: p2.QuoteStart, Before: p2.Before},
		After: p2.After, Summary: p2.Summary, Comments: p2.Comments,
	})
	if !reflect.DeepEqual(acc2.Settled, []collab.CommentRef{ref(c2)}) {
		t.Fatalf("acc2 settled: %+v", acc2)
	}

	// Conflicting edit linked to c3 must fail and NEVER settle c3.
	if _, err := n.acceptPassage(acceptInput{
		passageInput: passageInput{Path: path, Revision: base.Revision, QuoteStart: p2.QuoteStart, Before: "第二段原文。"},
		After: "冲突改法", Summary: "冲突测试", Comments: []collab.CommentRef{ref(c3)},
	}); !errors.Is(err, errStale) {
		t.Fatalf("expected conflict: %v", err)
	}

	// Edit c1 before accepting p1 (version bumps 0 -> 1): p1 edit still applies via disjoint mapping,
	// but modified c1 MUST NOT be settled!
	c1Edited := callCollab[commentResult](t, s, "mu_comment", appCommentInput{
		Path: path, Revision: acc2.Revision, ID: c1.ID, Version: 0, Quote: "第一段原文。", QuoteStart: p1.QuoteStart, Body: "补充新要求",
	}).Event
	if c1Edited.Version != 1 {
		t.Fatalf("expected version 1: %+v", c1Edited)
	}
	acc1 := callCollab[acceptResult](t, s, "mu_accept_edit", acceptInput{
		passageInput: passageInput{Path: path, Revision: p1.Revision, QuoteStart: p1.QuoteStart, Before: p1.Before},
		After: p1.After, Summary: p1.Summary, Comments: p1.Comments,
	})
	if len(acc1.Settled) != 0 {
		t.Fatalf("stale comment version was settled: %+v", acc1)
	}

	// Verify final note and comment states: c2 addressed, c1 (v1) & unselected c3 (v0) still open and unread.
	got, err := n.read(path)
	if err != nil || got.Content != "第一段简短版。\n\n第二段细节版。\n\n第三段原文。" {
		t.Fatalf("final note: %+v %v", got, err)
	}
	byID := map[string]collab.Event{}
	for _, ev := range callCollab[eventList](t, s, "mu_activity", pathInput{Path: path}).Events {
		if ev.Author == collab.AuthorUser {
			byID[ev.ID] = ev
		}
	}
	if !byID[c2.ID].Addressed || byID[c1.ID].Addressed || byID[c1.ID].Read || byID[c3.ID].Addressed || byID[c3.ID].Read {
		t.Fatalf("unexpected comment states: %+v", byID)
	}
}
