package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBridgeDiscoversToolsOfflineAndRecovers(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "cloud.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	var offline atomic.Bool
	offline.Store(true)
	// A different advertised URL ensures the bridge resolves links before forwarding.
	handler, err := n.PublicHandlerWithWeb("test", "https://remote.example.test", http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer host.Close()
	profile, err := cloud.NewClient(host.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	local, agent := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- RunBridge(ctx, profile, local) }()
	s, err := skillClient(t).Connect(ctx, agent, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := s.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 24 {
		t.Fatalf("offline discovery: %v %v", tools, err)
	}
	checkPlainReplyTool(t, tools.Tools)
	checkHTMLSkill(t, s, tools.Tools)
	checkPreview(t, s, tools.Tools)
	for _, tool := range tools.Tools {
		if tool.Name == "bind_webhook" {
			t.Fatal("comment webhook still advertised")
		}
	}
	call := func(name string, args any, fail bool) {
		t.Helper()
		result, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result.IsError != fail {
			t.Fatalf("%s: %v %v", name, result, err)
		}
	}
	const path = "project/设计.md"
	call("list_notes", struct{}{}, true)
	if os.Getenv("MU_CHROMIUM") != "" {
		call("export_mu_html", exportInput{HTML: "<p>Preview offline</p>"}, false)
	}
	offline.Store(false)
	checkSpaces(t, s, tools.Tools)
	call("write_note", writeInput{Path: "a/b/new.md", Content: "blocked"}, true)
	call("write_note", writeInput{Path: path, Content: "A"}, false)
	link := host.URL + "/app/#note=" + path
	call("read_note", pathInput{Path: link}, false)
	web := callCollab[webLinkResult](t, s, "mu_web_link", webLinkInput{Path: link})
	if web.URL != "https://remote.example.test/app/#note=project%2F%E8%AE%BE%E8%AE%A1.md&review=1" || web.LocalOnly || web.Path != path || web.Revision != cloud.Revision("A") {
		t.Fatalf("expected the server's public origin, got %+v", web)
	}
	checkPreviewResult(t, s, previewInput{Path: link}, previewResult{Path: path, Markdown: "A", Revision: cloud.Revision("A")})
	if os.Getenv("MU_CHROMIUM") != "" {
		call("export_mu_html", exportInput{Path: link, Format: "markdown"}, false)
	}
	call("read_note", pathInput{Path: "https://other.test/app/#note=" + path}, true)
	call("write_note", writeInput{Path: link, Revision: cloud.Revision("A"), Content: "B"}, false)
	call("write_note", writeInput{Path: path, Revision: cloud.Revision("A"), Content: "stale"}, true)
	offline.Store(true)
	call("read_note", pathInput{Path: path}, true)
	offline.Store(false)
	call("read_note", pathInput{Path: path}, false)
	if note, err := n.read(path); err != nil || note.Content != "B" {
		t.Fatalf("remote note: %v %v", note, err)
	}
	reply := callCollab[commentResult](t, s, "post_comment", commentInput{Path: link, Body: "**完成**\n`a_b`"})
	if reply.Event.Body != "完成\na_b" {
		t.Fatalf("bridge reply: %+v", reply)
	}
	var refs []collab.CommentRef
	for _, id := range []string{"one", "two"} {
		user := collab.New(collab.Event{ID: id, Kind: collab.KindComment, Author: collab.AuthorUser, Body: id})
		if _, err := n.addEvents(path, []collab.Event{user}); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, collab.CommentRef{ID: id})
	}
	timeline := callCollab[timelineResult](t, s, "get_timeline", timelineInput{Path: link})
	batch := settleInput{Path: link, Revision: timeline.Revision, Comments: refs, Body: "**done**"}
	summary := callCollab[commentResult](t, s, "settle_comments", batch)
	if summary.Event.Body != "done" || len(summary.Event.Settles) != 2 || callCollab[commentResult](t, s, "settle_comments", batch).Event.ID != summary.Event.ID {
		t.Fatalf("bridge settlement: %+v", summary)
	}
	pending := callCollab[commentResult](t, s, "mu_comment", appCommentInput{
		Path: link, Revision: timeline.Revision, Quote: "B", QuoteStart: 1, Body: "change B",
	}).Event
	rep := "C"
	prop := callCollab[proposalResult](t, s, "propose_edit", proposalInput{
		Path: link, Revision: timeline.Revision, Summary: "replace B", Quote: "B", Replacement: &rep,
		Comments: []collab.CommentRef{{ID: pending.ID, Version: pending.Version}},
	})
	if len(prop.Comments) != 1 || prop.Comments[0].ID != pending.ID {
		t.Fatalf("bridge proposal comments: %+v", prop)
	}
	acc := callCollab[acceptResult](t, s, "mu_accept_edit", acceptInput{
		passageInput: passageInput{Path: link, Revision: prop.Revision, QuoteStart: prop.QuoteStart, Before: prop.Before},
		After:        prop.After, Summary: prop.Summary, Comments: prop.Comments,
	})
	if len(acc.Settled) != 1 || acc.Settled[0].ID != pending.ID {
		t.Fatalf("bridge accept settlement: %+v", acc)
	}
	s.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
