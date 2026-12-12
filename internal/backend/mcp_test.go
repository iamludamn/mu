package backend

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
	if err != nil || len(tools.Tools) != 9 {
		t.Fatalf("list tools: %v, %v", tools, err)
	}
	call := func(name string, input any, wantError bool) {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: input})
		if err != nil || result.IsError != wantError {
			t.Fatalf("%s: %v, %v", name, result, err)
		}
	}
	const name = "plans/week.md"
	call("write_note", writeInput{Path: name, Content: "monday"}, false)
	note, err := n.read(name)
	if err != nil || note.Content != "monday" {
		t.Fatalf("read back %v, %v", note, err)
	}
	call("get_agui_spec", struct{}{}, false)
	call("list_notes", struct{}{}, false)
	call("read_note", pathInput{name}, false)
	call("write_note", writeInput{Path: name, Content: "tuesday", Revision: note.Revision}, false)
	call("delete_note", deleteInput{name, note.Revision}, true)
	note, err = n.read(name)
	if err != nil || note.Content != "tuesday" {
		t.Fatalf("after stale deletion %v, %v", note, err)
	}
	call("delete_note", deleteInput{name, note.Revision}, false)
	call("read_note", pathInput{name}, true)
}

func TestWriteOpenUI(t *testing.T) {
	_, _, session := collabServer(t, 0)
	const path = "plans/launch.md"
	spec := callCollab[struct{ SourceExample string }](t, session, "get_agui_spec", struct{}{})
	source := spec.SourceExample
	block := "```openui\n" + source + "\n```"
	first := "# 进度\n\n" + block
	created := callCollab[revisionResult](t, session, "write_openui", map[string]string{
		"path": path, "title": "进度", "source": strings.ReplaceAll(source, "\n", "\r\n"),
	})
	if note := callCollab[Note](t, session, "read_note", pathInput{path}); note.Content != first || note.Revision != created.Revision {
		t.Fatalf("created note: %+v", note)
	}
	appended := callCollab[revisionResult](t, session, "write_openui", map[string]string{
		"path": path, "revision": created.Revision, "source": source, "summary": "Update the plan",
	})
	reject := func(input map[string]string) {
		t.Helper()
		input["path"] = path
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "write_openui", Arguments: input})
		if err != nil || !result.IsError {
			t.Fatalf("expected tool error, got %+v, %v", result, err)
		}
	}
	reject(map[string]string{"source": source})
	reject(map[string]string{"source": source, "revision": created.Revision})
	reject(map[string]string{"source": source, "revision": appended.Revision, "title": "Do not rename"})
	for _, bad := range []string{"", "text = Heading(\"Not root\")", block, source + "\r  ````\r# Escaped", source + strings.Repeat("🌐", 8192)} {
		reject(map[string]string{"source": bad, "revision": appended.Revision})
	}
	timeline := callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: path, SinceID: created.EventID})
	if timeline.Revision != appended.Revision || timeline.Content != first+"\n\n"+block || len(timeline.Events) != 1 {
		t.Fatalf("appended note: %+v", timeline)
	}
	event := timeline.Events[0]
	if event.ID != appended.EventID || event.Summary != "Update the plan" || event.Before != first || event.After != timeline.Content {
		t.Fatalf("append event: %+v", event)
	}
}

func TestWriteOpenUIBoundaries(t *testing.T) {
	n, _, _ := collabServer(t, 0)
	const name = "checks.md"
	const heading = `root = Heading("")`
	source := `root = Heading("` + strings.Repeat("🌐", (16384-len(heading))/2) + `")`
	if _, err := n.writeOpenUI(openUIInput{Path: name, Title: "Line\nbreak", Source: source}); err == nil {
		t.Fatal("accepted a multiline title")
	}
	if _, err := n.writeOpenUI(openUIInput{Path: name, Source: source + " "}); err == nil {
		t.Fatal("accepted 16385 UTF-16 units")
	}
	prefix := "# Plan\r\n\r\n  ````md\r\n```\r\n"
	rev, err := n.change(name, "", &prefix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.writeOpenUI(openUIInput{Path: name, Revision: rev, Source: source}); err == nil {
		t.Fatal("appended within an unfinished fence")
	}
	closed := prefix + "`````\r\n"
	rev, err = n.change(name, rev, &closed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.writeOpenUI(openUIInput{Path: name, Revision: rev, Source: source}); err != nil {
		t.Fatal(err)
	}
	if note, err := n.read(name); err != nil || note.Content != closed+"\r\n```openui\r\n"+source+"\r\n```" {
		t.Fatalf("CRLF or source changed, read error: %v", err)
	}
}
