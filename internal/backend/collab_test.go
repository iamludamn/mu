package backend

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func collabServer(t *testing.T, debounce time.Duration) (*Notebook, *cloud.Client, *mcp.ClientSession) {
	t.Helper()
	n, err := OpenWithWebhookDebounce(filepath.Join(t.TempDir(), "notebook.db"), debounce)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	handler := n.Handler("test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			r.Header.Set("Authorization", "Bearer test")
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := cloud.NewClient(server.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "collab test", Version: "1"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return n, client, session
}

func callCollab[T any](t *testing.T, session *mcp.ClientSession, tool string, input any) T {
	t.Helper()
	var got T
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: input})
	if err != nil || res.IsError {
		t.Fatalf("%s: %+v %v", tool, res, err)
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("%s: %s: %v", tool, data, err)
	}
	return got
}

func TestCollaborationMCPWebhookAndRename(t *testing.T) {
	n, client, session := collabServer(t, 75*time.Millisecond)
	const name, second, secret = "drafts/note.md", "second.md", "test-secret"
	type delivery struct {
		payload   webhookPayload
		signature string
		body      []byte
	}
	deliveries := make(chan delivery, 10)
	callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var d delivery
		d.body, _ = io.ReadAll(r.Body)
		if err := json.Unmarshal(d.body, &d.payload); err != nil || r.Method != http.MethodPost {
			t.Errorf("invalid callback: %s %v", r.Method, err)
		}
		d.signature = r.Header.Get("X-Mu-Signature")
		deliveries <- d
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(callback.Close)
	original := callCollab[revisionResult](t, session, "write_note", writeInput{Path: name, Content: "first"})
	edit := callCollab[revisionResult](t, session, "write_note", writeInput{Path: name, Content: "second", Revision: original.Revision, Summary: " 改写\n开头 "})
	timeline := callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: name, SinceID: original.EventID})
	if edit.EventID == "" || timeline.Revision != edit.Revision || timeline.Content != "second" || len(timeline.Events) != 1 {
		t.Fatalf("edit: %+v timeline: %+v", edit, timeline)
	}
	ev := timeline.Events[0]
	if ev.ID != edit.EventID || ev.Before != "first" || ev.After != "second" || ev.Summary != "改写 开头" || ev.Author != collab.AuthorAgent || ev.Kind != collab.KindUpdate {
		t.Fatalf("update: %+v", ev)
	}

	result := callCollab[webhookResult](t, session, "bind_webhook", webhookInput{URL: callback.URL + "/default"})
	if !result.Bound || result.Scope != "workspace" {
		t.Fatalf("default binding: %+v", result)
	}
	result = callCollab[webhookResult](t, session, "bind_webhook", webhookInput{Path: name, URL: callback.URL, Secret: secret})
	if !result.Bound || result.Scope != name {
		t.Fatalf("note binding: %+v", result)
	}
	post := func(path string, events ...collab.Event) []collab.Event {
		t.Helper()
		list, err := client.PostEvents(t.Context(), n.id, path, events)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	comment := func(body string) collab.Event {
		return collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: body, Quote: "quote"})
	}
	comments := []collab.Event{comment("one"), comment("two"), comment("three")}
	for i := range comments {
		comments[i].CreatedAt = comments[0].CreatedAt.Add(time.Duration(i) * time.Nanosecond)
	}
	// Separate HTTP transactions exercise the debounce across batches.
	post(name, comments[0])
	post(name, comments[1:]...)
	select {
	case got := <-deliveries:
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(got.body)
		want := webhookPayload{EventID: comments[2].ID, Workspace: n.id, NotePath: name, Author: collab.AuthorUser,
			Count: 3, LatestQuote: "quote", LatestBody: "three", Timestamp: comments[2].CreatedAt}
		if got.signature != "sha256="+hex.EncodeToString(mac.Sum(nil)) || got.payload != want {
			t.Fatalf("callback: %+v %s", got.payload, got.signature)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("webhook timed out")
	}
	post(name, comments...)
	timeline = callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: name, SinceID: edit.EventID})
	if len(timeline.Events) != 3 {
		t.Fatalf("comments: %+v", timeline)
	}
	for _, item := range timeline.Events {
		if item.Addressed {
			t.Fatalf("comment prematurely addressed: %+v", item)
		}
	}
	response := callCollab[commentResult](t, session, "post_comment", commentInput{Path: name, Body: "Done"})
	timeline = callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: name, SinceID: edit.EventID})
	if len(timeline.Events) != 4 || timeline.Events[3].ID != response.Event.ID {
		t.Fatalf("agent response: %+v", timeline)
	}
	for _, item := range timeline.Events[:3] {
		if !item.Addressed {
			t.Fatalf("unaddressed: %+v", item)
		}
	}

	callCollab[revisionResult](t, session, "write_note", writeInput{Path: second, Content: "initial"})
	last := comment("fallback")
	post(second, last)
	select {
	case got := <-deliveries:
		if got.payload.NotePath != second || got.payload.EventID != last.ID || got.signature != "" {
			t.Fatalf("workspace webhook: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("workspace webhook timed out")
	}
	rev := callCollab[revisionResult](t, session, "write_note", writeInput{Path: second, Content: "new", Revision: cloud.Revision("initial")})
	timeline = callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: second})
	if len(timeline.Events) != 3 || !timeline.Events[1].Addressed || timeline.Events[2].ID != rev.EventID {
		t.Fatalf("addressed on write: %+v", timeline)
	}
	post(second, collab.New(collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorUser, Before: "new", After: "local"}))
	select {
	case got := <-deliveries:
		t.Fatalf("unexpected echo or duplicate: %+v", got)
	case <-time.After(250 * time.Millisecond):
	}

	const renamed = "archive/note.md"
	data, err := json.Marshal(map[string]cloud.CaseMove{name: {To: renamed, Revision: edit.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/rename", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer test")
	req.Header.Set("Mu-Workspace", n.id)
	rec := httptest.NewRecorder()
	n.Handler("test").ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	binding, err := client.GetWebhook(t.Context(), n.id, renamed)
	if err != nil || binding.Secret != secret || binding.UpdatedAt.IsZero() {
		t.Fatalf("renamed binding: %+v %v", binding, err)
	}
	if events, err := client.GetEvents(t.Context(), n.id, renamed); err != nil || len(events) != 6 {
		t.Fatalf("renamed events: %+v %v", events, err)
	}
	if events, err := client.GetEvents(t.Context(), n.id, name); err != nil || events == nil || len(events) != 0 {
		t.Fatalf("old timeline: %+v %v", events, err)
	}
	if err := client.SetWebhook(t.Context(), n.id, renamed, collab.WebhookBinding{}); err != nil {
		t.Fatal(err)
	}
	if binding, err := client.GetWebhook(t.Context(), n.id, renamed); err != nil || binding.URL != "" {
		t.Fatalf("deleted binding: %+v %v", binding, err)
	}
	if err := client.SetWebhook(t.Context(), n.id, "", collab.WebhookBinding{URL: "http://example.com", Secret: secret}); err == nil {
		t.Fatal("accepted insecure webhook")
	}
}

func TestSyncCollaborationWithIndependentMCPUpdates(t *testing.T) {
	n, client, session := collabServer(t, 20*time.Millisecond)
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	dir := t.TempDir()
	collabFile, err := files.CollabStatePath(dir)
	if err != nil {
		t.Fatal(err)
	}
	local, err := collab.Open(collabFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { local.Close() })
	state, err := files.SyncStatePath(dir)
	if err != nil {
		t.Fatal(err)
	}
	const name = "drafts/note.md"
	if err := files.Mkdir("drafts"); err != nil {
		t.Fatal(err)
	}
	if err := files.Create(name, "local"); err != nil {
		t.Fatal(err)
	}
	comment, err := local.Append(name, collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Quote: "local", Body: "edit this"})
	if err != nil {
		t.Fatal(err)
	}
	sync := func() cloud.Result {
		t.Helper()
		res, err := client.SyncWithOptions(t.Context(), files, state, cloud.SyncOptions{Collaboration: local})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	sync()
	if pending, err := local.PendingPush(name); err != nil || len(pending) != 0 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if events, err := client.GetEvents(t.Context(), n.id, name); err != nil || len(events) != 1 || events[0].ID != comment.ID {
		t.Fatalf("pushed events: %+v %v", events, err)
	}
	write := callCollab[revisionResult](t, session, "write_note", writeInput{Path: name, Content: "# Remote", Revision: cloud.Revision("local")})
	commented := callCollab[commentResult](t, session, "post_comment", commentInput{Path: name, Body: "Changed title"})
	if result := sync(); result.Pulled != 1 || !result.EventsChanged {
		t.Fatalf("sync: %+v", result)
	}
	if body, err := files.Read(name); err != nil || body != "# Remote" || strings.Contains(body, write.EventID) {
		t.Fatalf("Markdown: %q %v", body, err)
	}
	if events, err := local.Events(name); err != nil || len(events) != 3 || !events[0].Addressed ||
		events[1].ID != write.EventID || events[2].ID != commented.Event.ID {
		t.Fatalf("local events: %+v %v", events, err)
	}
	callCollab[commentResult](t, session, "post_comment", commentInput{Path: name, Body: "One more thought"})
	if result := sync(); result.Pulled != 0 || !result.EventsChanged {
		t.Fatalf("comment-only sync: %+v", result)
	}
	if result := sync(); result.EventsChanged {
		t.Fatalf("unchanged timeline: %+v", result)
	}
	binding := collab.WebhookBinding{URL: "https://example.com/webhook"}
	if err := client.SetWebhook(t.Context(), n.id, name, binding); err != nil {
		t.Fatal(err)
	}
	if err := files.Rename("drafts", "archive"); err != nil {
		t.Fatal(err)
	}
	if err := local.QueueRename("drafts", "archive"); err != nil {
		t.Fatal(err)
	}
	const renamed = "archive/note.md"
	if _, err := local.Append(renamed, collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: "Check the renamed note"}); err != nil {
		t.Fatal(err)
	}
	sync()
	if events, err := client.GetEvents(t.Context(), n.id, renamed); err != nil || len(events) != 5 {
		t.Fatalf("synced renamed timeline: %+v %v", events, err)
	}
	if got, err := client.GetWebhook(t.Context(), n.id, renamed); err != nil || got.URL != binding.URL {
		t.Fatalf("synced renamed binding: %+v %v", got, err)
	}
	if events, err := client.GetEvents(t.Context(), n.id, name); err != nil || len(events) != 0 {
		t.Fatalf("old remote timeline: %+v %v", events, err)
	}
}

func TestEventHTTPValidatesWorkspaceAndAcceptsSingleEvent(t *testing.T) {
	n, _, _ := collabServer(t, 20*time.Millisecond)
	const name = "note.md"
	body := "test"
	if _, err := n.change(name, "", &body); err != nil {
		t.Fatal(err)
	}
	handler := n.Handler("test")
	do := func(method, path, workspace string, data []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("Mu-Workspace", workspace)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	path := "/v1/events?path=" + name
	if rec := do(http.MethodGet, path, "wrong", nil); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("wrong workspace: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/v1/events?path=../note.md", n.id, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid path: %d", rec.Code)
	}
	ev := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: "hey"})
	data, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	rec := do(http.MethodPost, path, n.id, data)
	var got eventList
	if err := json.NewDecoder(rec.Body).Decode(&got); rec.Code != http.StatusOK || err != nil || len(got.Events) != 1 || got.Events[0].ID != ev.ID {
		t.Fatalf("single event POST: %d %+v %v", rec.Code, got, err)
	}
}
