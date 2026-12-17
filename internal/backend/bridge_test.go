package backend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	handler, err := n.PublicHandler("test", "https://remote.example.test")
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
	const path = "project/设计.md"
	const address = "http://127.0.0.1:1234/open/example"
	go func() {
		done <- RunBridge(ctx, profile, local, func(_ context.Context, name string) (string, error) {
			if name != path {
				return "", errors.New("unavailable")
			}
			return address, nil
		})
	}()
	s, err := skillClient(t).Connect(ctx, agent, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := s.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 10 {
		t.Fatalf("offline discovery: %v %v", tools, err)
	}
	checkPlainReplyTool(t, tools.Tools)
	checkHTMLSkill(t, s, tools.Tools)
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
		if !fail && (name == "read_note" || name == "write_note" || name == "get_note_link" || name == "get_timeline") {
			if result.StructuredContent.(map[string]any)["browserUrl"] != address || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, address) {
				t.Fatal("missing browser link", name)
			}
		}
	}
	call("get_note_link", pathInput{Path: host.URL + "/app/#note=" + path}, false)
	call("get_note_link", pathInput{Path: "missing.md"}, true)
	call("list_notes", struct{}{}, true)
	if os.Getenv("MU_CHROMIUM") != "" {
		call("export_mu_html", exportInput{HTML: "<p>Preview offline</p>"}, false)
	}
	offline.Store(false)
	call("write_note", writeInput{Path: "a/b/new.md", Content: "blocked"}, true)
	call("write_note", writeInput{Path: path, Content: "A"}, false)
	link := host.URL + "/app/#note=" + path
	call("read_note", pathInput{Path: link}, false)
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
	call("get_timeline", timelineInput{Path: link}, false)
	timeline := callCollab[timelineResult](t, s, "get_timeline", timelineInput{Path: link})
	batch := settleInput{Path: link, Revision: timeline.Revision, Comments: refs, Body: "**done**"}
	summary := callCollab[commentResult](t, s, "settle_comments", batch)
	if summary.Event.Body != "done" || len(summary.Event.Settles) != 2 || callCollab[commentResult](t, s, "settle_comments", batch).Event.ID != summary.Event.ID {
		t.Fatalf("bridge settlement: %+v", summary)
	}
	s.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
