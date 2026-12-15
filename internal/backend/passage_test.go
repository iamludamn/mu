package backend

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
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
