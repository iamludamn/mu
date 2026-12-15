package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/collab"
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
	client := skillClient(t)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 10 {
		t.Fatalf("list tools: %v, %v", tools, err)
	}
	checkPlainReplyTool(t, tools.Tools)
	checkHTMLSkill(t, session, tools.Tools)
	checkPreview(t, session, tools.Tools)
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
	const deep = "plans/archive/legacy.md"
	call("write_note", writeInput{Path: deep, Content: "blocked"}, true)
	previous := "synced"
	rev, err := n.change(deep, "", &previous)
	if err != nil {
		t.Fatal(err)
	}
	call("read_note", pathInput{deep}, false)
	call("write_note", writeInput{Path: deep, Revision: rev, Content: "edited"}, false)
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

func checkPlainReplyTool(t *testing.T, tools []*mcp.Tool) {
	t.Helper()
	found := false
	for _, tool := range tools {
		if tool.Name == "settle_comments" && strings.Contains(tool.Description, "plain text") && strings.Contains(tool.Description, "write_note") {
			found = true
		}
	}
	if !found {
		t.Fatal("missing settlement workflow")
	}
	for _, tool := range tools {
		if tool.Name != "post_comment" {
			continue
		}
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var input struct {
			Properties map[string]struct{ Description string }
		}
		if err := json.Unmarshal(schema, &input); err != nil {
			t.Fatal(err)
		}
		body := input.Properties["body"].Description
		if !strings.Contains(tool.Description, "plain text") || !strings.Contains(body, "plain text") || !strings.Contains(body, "line breaks") {
			t.Fatalf("missing plain text instructions: %s, %s", tool.Description, body)
		}
		return
	}
	t.Fatal("missing post_comment")
}

func TestAgentRepliesArePlainText(t *testing.T) {
	n, client, session := collabServer(t)
	const path = "draft.md"
	const content = "# **文档**\n\n`abc`"
	callCollab[revisionResult](t, session, "write_note", writeInput{Path: path, Content: content})
	user := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: "**原样**", Quote: "`abc`"})
	legacy := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: "**历史**\n`code`"})
	if _, err := client.PostEvents(t.Context(), n.id, path, []collab.Event{user, legacy}); err != nil {
		t.Fatal(err)
	}
	result := callCollab[commentResult](t, session, "post_comment", commentInput{Path: path, Body: "**已改**\n`**literal**` [文档](https://example.org/x)", ReplyTo: user.ID})
	const want = "已改\n**literal** 文档 (https://example.org/x)"
	if result.Event.Body != want || !result.Event.PlainText || result.Event.ReplyTo != user.ID {
		t.Fatalf("response: %+v", result)
	}
	timeline := callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: path})
	if timeline.Content != content {
		t.Fatalf("changed Markdown: %q", timeline.Content)
	}
	check := func(events []collab.Event, history string) {
		t.Helper()
		byID := map[string]collab.Event{}
		for _, ev := range events {
			byID[ev.ID] = ev
		}
		if byID[legacy.ID].Body != history || byID[result.Event.ID].Body != want || byID[user.ID].Body != user.Body || byID[user.ID].Quote != user.Quote || !byID[user.ID].Addressed {
			t.Fatalf("events: %+v", events)
		}
	}
	check(timeline.Events, "历史\ncode")
	raw, err := client.GetEvents(t.Context(), n.id, path)
	if err != nil {
		t.Fatal(err)
	}
	check(raw, legacy.Body)
}
