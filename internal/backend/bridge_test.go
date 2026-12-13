package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamludamn/mu/internal/cloud"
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
	go func() { done <- RunBridge(ctx, profile, local) }()
	s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, agent, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := s.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 6 {
		t.Fatalf("offline discovery: %v %v", tools, err)
	}
	checkPlainReplyTool(t, tools.Tools)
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
	offline.Store(false)
	call("write_note", writeInput{Path: path, Content: "A"}, false)
	link := host.URL + "/app/#note=" + path
	call("read_note", pathInput{Path: link}, false)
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
	s.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
