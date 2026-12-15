package backend

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

func collabServer(t *testing.T) (*Notebook, *cloud.Client, *mcp.ClientSession) {
	t.Helper()
	n, err := Open(filepath.Join(t.TempDir(), "notebook.db"))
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

func TestCollaborationMCPAndRename(t *testing.T) {
	n, client, session := collabServer(t)
	const name, second = "drafts/note.md", "second.md"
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
	// Retrying events across batches must not duplicate comments.
	post(name, comments[0])
	post(name, comments[1:]...)
	post(name, comments...)
	timeline = callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: name, SinceID: edit.EventID})
	if len(timeline.Events) != 3 {
		t.Fatalf("comments: %+v", timeline)
	}
	for _, item := range timeline.Events {
		if !item.Read || item.Addressed {
			t.Fatalf("comment prematurely addressed: %+v", item)
		}
	}
	response := callCollab[commentResult](t, session, "post_comment", commentInput{Path: name, Body: "Done", ReplyTo: comments[1].ID})
	timeline = callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: name, SinceID: edit.EventID})
	if len(timeline.Events) != 4 || timeline.Events[3].ID != response.Event.ID {
		t.Fatalf("agent response: %+v", timeline)
	}
	for _, item := range timeline.Events[:3] {
		if item.Addressed != (item.ID == comments[1].ID) {
			t.Fatalf("wrong reply target: %+v", item)
		}
	}

	callCollab[revisionResult](t, session, "write_note", writeInput{Path: second, Content: "initial"})
	post(second, comment("another note"))
	rev := callCollab[revisionResult](t, session, "write_note", writeInput{Path: second, Content: "new", Revision: cloud.Revision("initial")})
	timeline = callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: second})
	if len(timeline.Events) != 3 || timeline.Events[1].Addressed || !timeline.Events[1].Read || timeline.Events[2].ID != rev.EventID {
		t.Fatalf("addressed on write: %+v", timeline)
	}
	post(second, collab.New(collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorUser, Before: "new", After: "local"}))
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
	if events, err := client.GetEvents(t.Context(), n.id, renamed); err != nil || len(events) != 6 {
		t.Fatalf("renamed events: %+v %v", events, err)
	}
	if events, err := client.GetEvents(t.Context(), n.id, name); err != nil || events == nil || len(events) != 0 {
		t.Fatalf("old timeline: %+v %v", events, err)
	}
}

func TestSyncCollaborationWithIndependentMCPUpdates(t *testing.T) {
	n, client, session := collabServer(t)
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
	if events, err := local.Events(name); err != nil || len(events) != 3 || !events[0].OpenComment() ||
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
	if events, err := client.GetEvents(t.Context(), n.id, name); err != nil || len(events) != 0 {
		t.Fatalf("old remote timeline: %+v %v", events, err)
	}
}

func TestEventHTTPValidatesWorkspaceAndAcceptsSingleEvent(t *testing.T) {
	n, _, _ := collabServer(t)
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

func TestBrowserUpdatesOnlyReadAgentSnapshots(t *testing.T) {
	n, client, session := collabServer(t)
	const path = "review.md"
	created := callCollab[revisionResult](t, session, "write_note", writeInput{Path: path, Content: "original"})
	comment := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: "private comment"})
	if _, err := client.PostEvents(t.Context(), n.id, path, []collab.Event{comment}); err != nil {
		t.Fatal(err)
	}
	edit := callCollab[revisionResult](t, session, "write_note", writeInput{Path: path, Content: "revised", Revision: created.Revision})
	handler := n.Handler("test")
	request := func(method, token, workspace, rev string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/updates?path="+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Mu-Workspace", workspace)
		req.Header.Set("If-Match", `"`+rev+`"`)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	for _, tc := range []struct {
		method, token, workspace, rev string
		want                          int
	}{
		{"GET", "bad", n.id, edit.Revision, 401}, {"GET", "test", "other", edit.Revision, 412},
		{"GET", "test", n.id, created.Revision, 412}, {"POST", "test", n.id, edit.Revision, 405},
	} {
		if got := request(tc.method, tc.token, tc.workspace, tc.rev); got.Code != tc.want {
			t.Fatalf("got %d, want %d", got.Code, tc.want)
		}
	}
	rec := request("GET", "test", n.id, edit.Revision)
	var result eventList
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Events) != 2 ||
		result.Events[1].ID != edit.EventID || result.Events[1].Before != "original" || result.Events[1].After != "revised" ||
		strings.Contains(rec.Body.String(), comment.Body) {
		t.Fatalf("updates: %d %s", rec.Code, rec.Body)
	}
	events, err := client.GetEvents(t.Context(), n.id, path)
	if err != nil || len(events) != 3 || events[1].ID != comment.ID || !events[1].OpenComment() {
		t.Fatalf("comment changed: %+v %v", events, err)
	}
}

func TestLegacyCommentWebhooksAreInactive(t *testing.T) {
	t.Parallel()
	n, client, session := collabServer(t)
	callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected comment callback: %s", r.Method)
	}))
	defer callback.Close()
	raw, err := json.Marshal(map[string]string{"url": callback.URL})
	if err != nil {
		t.Fatal(err)
	}
	// Old notebooks used a zero byte for the workspace default and paths for note overrides.
	if err := n.db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte("webhooks"))
		if err != nil {
			return err
		}
		if err := b.Put([]byte{0}, raw); err != nil {
			return err
		}
		return b.Put([]byte("bound.md"), raw)
	}); err != nil {
		t.Fatal(err)
	}
	handler := n.Handler("test")
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		req := httptest.NewRequest(method, "/v1/webhook", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("Mu-Workspace", n.id)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s /v1/webhook: %d", method, rec.Code)
		}
	}
	for _, name := range []string{"bound.md", "default.md"} {
		callCollab[revisionResult](t, session, "write_note", writeInput{Path: name, Content: "draft"})
		comment := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: "review"})
		if _, err := client.PostEvents(t.Context(), n.id, name, []collab.Event{comment}); err != nil {
			t.Fatal(err)
		}
	}
	// Allow the former 2.5-second delivery timer to fire.
	<-time.After(3 * time.Second)
}

func TestCommentEditsAcrossDevicesAndAgentReads(t *testing.T) {
	n, client, session := collabServer(t)
	const name = "note.md"
	callCollab[revisionResult](t, session, "write_note", writeInput{Path: name, Content: "abc abc"})
	device := func() *collab.Store {
		s, err := collab.Open(filepath.Join(t.TempDir(), "events.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	a, b := device(), device()
	sync := func(s *collab.Store) []collab.Event {
		t.Helper()
		pending, err := s.PendingPush(name)
		if err != nil {
			t.Fatal(err)
		}
		remote, err := client.PostEvents(t.Context(), n.id, name, pending)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.MergeSynced(name, n.id, "", remote, pending); err != nil {
			t.Fatal(err)
		}
		events, err := s.Events(name)
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	save := func(s *collab.Store, ev collab.Event, body string) collab.Event {
		t.Helper()
		ev.Body = body
		got, err := s.SaveComment(name, ev)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	original := save(a, collab.Event{Quote: "abc", QuoteStart: 1}, "first")
	sync(a)
	other := sync(b)
	edit := save(b, other[1], "new\ntext")
	sync(b)
	got := sync(a)
	if len(got) != 2 || got[1].ID != original.ID || !got[1].OpenComment() || got[1].Body != edit.Body || !got[1].CreatedAt.Equal(original.CreatedAt) {
		t.Fatalf("synced edit: %+v", got)
	}
	// Server commits one of two offline edits. Recover the other without overwriting it.
	save(a, got[1], "device A")
	save(b, edit, "device B")
	sync(a)
	got = sync(b)
	if len(got) != 3 || got[1].Body != "device A" || got[2].Body != "device B" {
		t.Fatalf("concurrent edits: %+v", got)
	}
	sync(b)
	last := save(b, collab.Event{Quote: "abc", QuoteStart: 5}, "unread")
	sync(b)
	callCollab[Note](t, session, "read_note", pathInput{Path: name})
	callCollab[commentResult](t, session, "post_comment", commentInput{Path: name, Body: "general"})
	got = sync(a)
	if !got[1].OpenComment() || !got[2].OpenComment() || !got[3].OpenComment() {
		t.Fatalf("non-timeline read: %+v", got)
	}
	callCollab[timelineResult](t, session, "get_timeline", timelineInput{Path: name, SinceID: got[2].ID})
	// The agent read this comment while B's composer still held its old copy.
	save(b, last, "late addition")
	got = sync(b)
	if len(got) != 6 || !got[1].OpenComment() || !got[2].OpenComment() || !got[3].Read || got[3].Body != "unread" || got[5].Body != "late addition" || !got[5].OpenComment() {
		t.Fatalf("read race: %+v", got)
	}
	sync(b)
	callCollab[commentResult](t, session, "post_comment", commentInput{Path: name, Body: "targeted", ReplyTo: original.ID})
	got = sync(a)
	if len(got) != 7 || !got[1].Addressed || !got[2].OpenComment() || !got[5].OpenComment() {
		t.Fatalf("targeted reply: %+v", got)
	}
}

func TestSettleCommentsMCP(t *testing.T) {
	n, c, s := collabServer(t)
	const path = "draft.md"
	write := func(path, body, rev string) revisionResult {
		return callCollab[revisionResult](t, s, "write_note", writeInput{Path: path, Content: body, Revision: rev})
	}
	start := write(path, "before", "")
	write("other.md", "other", "")
	user := func(id string, version uint64) collab.Event {
		return collab.New(collab.Event{ID: id, Version: version, Kind: collab.KindComment, Author: collab.AuthorUser, Body: id})
	}
	post := func(path string, ev ...collab.Event) []collab.Event {
		t.Helper()
		items, err := c.PostEvents(t.Context(), n.id, path, ev)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	post("other.md", user("foreign", 0))
	post(path, user("a", 0), user("b", 2), user("skip", 0))
	before := callCollab[timelineResult](t, s, "get_timeline", timelineInput{Path: path})
	edit := write(path, "after", before.Revision)
	original := post(path, user("late", 0))
	a, b := collab.CommentRef{ID: "a"}, collab.CommentRef{ID: "b", Version: 2}
	in := settleInput{Path: path, Revision: edit.Revision, Comments: []collab.CommentRef{b, a}, Body: "**已修改**\n`a_b`"}
	reject := func(in settleInput) {
		t.Helper()
		res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "settle_comments", Arguments: in})
		if err != nil || !res.IsError {
			t.Fatalf("expected tool error for %+v, got %+v %v", in, res, err)
		}
	}
	for _, refs := range [][]collab.CommentRef{{}, {a, a}, {a, {ID: "foreign"}}, {a, {ID: "late"}}, {a, {ID: "b", Version: 1}}, {a, {ID: start.EventID}}, {a, {ID: "missing"}}} {
		bad := in
		bad.Comments = refs
		reject(bad)
	}
	bad := in
	bad.Revision = start.Revision
	reject(bad)
	bad = in
	bad.Body = " "
	reject(bad)
	if got := post(path); !reflect.DeepEqual(got, original) {
		t.Fatalf("partial commit: %+v", got)
	}
	result := callCollab[commentResult](t, s, "settle_comments", in).Event
	if result.Body != "已修改\na_b" || !result.PlainText || len(result.Settles) != 2 || result.ReplyTo != "" {
		t.Fatalf("reply %+v", result)
	}
	bad = in
	bad.Comments = []collab.CommentRef{a, {ID: "skip"}}
	reject(bad)
	bad = in
	bad.Body = "different"
	reject(bad)
	bad = in
	bad.Comments = []collab.CommentRef{{ID: result.ID}}
	reject(bad)
	write(path, "later", edit.Revision)
	in.Comments = []collab.CommentRef{a, b}
	if retry := callCollab[commentResult](t, s, "settle_comments", in); retry.Event.ID != result.ID {
		t.Fatal("retry duplicated reply")
	}
	got := post(path)
	if len(got) != len(original)+2 {
		t.Fatalf("unexpected events: %+v", got)
	}
	for _, ev := range got {
		if ev.Author == collab.AuthorUser && (ev.Addressed != (ev.ID == "a" || ev.ID == "b") || ev.Read != (ev.ID != "late")) {
			t.Fatalf("wrong status: %+v", ev)
		}
	}
	if other := post("other.md"); len(other) != 2 || !other[1].OpenComment() {
		t.Fatal(other)
	}
	db := filepath.Join(t.TempDir(), "sync.db")
	local, err := collab.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := local.MergeSynced(path, n.id, "rev", got, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := local.Close(); err != nil {
		t.Fatal(err)
	}
	local, err = collab.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if saved, err := local.Events(path); err != nil || !reflect.DeepEqual(saved, got) {
		t.Fatalf("reopened sync: %+v %v", saved, err)
	}
}

func TestConcurrentSettlement(t *testing.T) {
	n, _, _ := collabServer(t)
	const path = "a.md"
	body := "content"
	rev, err := n.change(path, "", &body)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if _, err := n.addEvents(path, []collab.Event{collab.New(collab.Event{ID: id, Kind: collab.KindComment, Author: collab.AuthorUser, Read: true, Body: id})}); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 2)
	for _, id := range []string{"a", "c"} {
		go func() {
			_, err := n.settleComments(settleInput{Path: path, Revision: rev, Comments: []collab.CommentRef{{ID: id}, {ID: "b"}}, Body: id})
			done <- err
		}()
	}
	if (<-done == nil) == (<-done == nil) {
		t.Fatal("expected exactly one committed batch")
	}
	got, err := n.timeline(path, "", nil)
	if err != nil || len(got.Events) != 4 || !got.Events[1].Addressed || got.Events[0].Addressed == got.Events[2].Addressed {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTargetedTimelineLeavesUnselectedCommentsEditable(t *testing.T) {
	n, c, s := collabServer(t)
	const path = "targeted.md"
	start := callCollab[revisionResult](t, s, "write_note", writeInput{Path: path, Content: "第一段\n\n第二段\n\n第三段"})
	post := func(ev ...collab.Event) {
		t.Helper()
		if _, err := c.PostEvents(t.Context(), n.id, path, ev); err != nil {
			t.Fatal(err)
		}
	}
	c1 := collab.New(collab.Event{ID: "c1", Kind: collab.KindComment, Author: collab.AuthorUser, Quote: "第一段", QuoteStart: 1, Body: "改一"})
	c2 := collab.New(collab.Event{ID: "c2", Version: 1, Kind: collab.KindComment, Author: collab.AuthorUser, Quote: "第二段", QuoteStart: 6, Body: "改二"})
	c3 := collab.New(collab.Event{ID: "c3", Kind: collab.KindComment, Author: collab.AuthorUser, Quote: "第三段", QuoteStart: 11, Body: "留着"})
	post(c1, c2, c3)
	reject := func(in any) {
		t.Helper()
		res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_timeline", Arguments: in})
		if err != nil || !res.IsError {
			t.Fatalf("expected error for %+v, got %+v %v", in, res, err)
		}
	}
	reject(map[string]any{"path": path, "comments": []collab.CommentRef{}})
	reject(timelineInput{Path: path, SinceID: start.EventID, Comments: []collab.CommentRef{{ID: "c1"}}})
	reject(timelineInput{Path: path, Comments: []collab.CommentRef{{ID: "c1"}, {ID: "c1"}}})
	reject(timelineInput{Path: path, Comments: []collab.CommentRef{{ID: "c2", Version: 0}}})
	reject(timelineInput{Path: path, Comments: []collab.CommentRef{{ID: "missing"}}})

	got := callCollab[timelineResult](t, s, "get_timeline", timelineInput{
		Path:     path,
		Comments: []collab.CommentRef{{ID: "c2", Version: 1}, {ID: "c1", Version: 0}},
	})
	if got.Revision != start.Revision || len(got.Events) != 2 || got.Events[0].ID != "c1" || got.Events[1].ID != "c2" || !got.Events[0].Read || !got.Events[1].Read {
		t.Fatalf("targeted timeline: %+v", got)
	}
	all, err := c.GetEvents(t.Context(), n.id, path)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]collab.Event{}
	for _, ev := range all {
		byID[ev.ID] = ev
	}
	if !byID["c1"].Read || !byID["c2"].Read || byID["c3"].Read || !byID["c3"].OpenComment() {
		t.Fatalf("unselected comment was locked: %+v", all)
	}
	// Unselected c3 must remain editable via mu_comment.
	edited := callCollab[commentResult](t, s, "mu_comment", appCommentInput{
		Path: path, Revision: start.Revision, ID: "c3", Version: 0, Quote: "第三段", QuoteStart: 11, Body: "改三",
	}).Event
	if edited.Version != 1 || edited.Body != "改三" {
		t.Fatalf("edited unselected comment: %+v", edited)
	}
}
