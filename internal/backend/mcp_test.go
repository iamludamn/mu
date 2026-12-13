package backend

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPAndSyncShareRevisions(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "mu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	handler := n.Handler("test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer test")
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 6 {
		t.Fatalf("list tools: %v, %v", tools, err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "bind_webhook" {
			t.Fatal("comment webhook still advertised")
		}
	}
	call := func(name string, input any, wantError bool) {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: input})
		if err != nil || result.IsError != wantError {
			t.Fatalf("%s: %v, %v", name, result, err)
		}
	}
	const name = "plans/文 稿+%#&.md"
	link := server.URL + "/app/#note=plans%2F文%20稿%2B%25%23%26.md"
	call("write_note", writeInput{Path: name, Content: "monday"}, false)
	note, err := n.read(name)
	if err != nil || note.Content != "monday" {
		t.Fatalf("read back %v, %v", note, err)
	}
	call("list_notes", struct{}{}, false)
	call("read_note", pathInput{name}, false)
	call("read_note", pathInput{link}, false)
	call("read_note", pathInput{link + "&note=another.md"}, true)
	call("write_note", writeInput{Path: server.URL + "/app/#note=missing.md", Content: "unsafe"}, true)
	call("write_note", writeInput{Path: link, Content: "tuesday", Revision: note.Revision}, false)
	call("write_note", writeInput{Path: link, Content: "stale", Revision: note.Revision}, true)
	call("delete_note", deleteInput{name, note.Revision}, true)
	note, err = n.read(name)
	if err != nil || note.Content != "tuesday" {
		t.Fatalf("after stale deletion %v, %v", note, err)
	}
	call("delete_note", deleteInput{name, note.Revision}, false)
	call("read_note", pathInput{name}, true)
}
