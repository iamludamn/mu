package backend

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func webSession(t *testing.T, h http.Handler) (string, *mcp.ClientSession) {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	profile, err := cloud.NewClient(server.URL, "temporary-web-test")
	if err != nil {
		t.Fatal(err)
	}
	session, err := skillClient(t).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp", HTTPClient: profile.MCPHTTPClient(),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return server.URL, session
}

func TestWebLinkOriginAndScope(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "web.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	const path = "plans/文 稿+%#&.md"
	const body = "private-markdown"
	rev, err := n.change(path, "", new(body))
	if err != nil {
		t.Fatal(err)
	}
	withWeb := func(endpoint string) http.Handler {
		h, err := n.PublicHandlerWithWeb("temporary-web-test", endpoint, http.NotFoundHandler())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := withWeb("")
	base, s := webSession(t, h)
	result := callCollab[webLinkResult](t, s, "mu_web_link", webLinkInput{Path: path, Revision: rev})
	if result != (webLinkResult{URL: base + "/app/#note=plans%2F%E6%96%87%20%E7%A8%BF%2B%25%23%26.md&review=1", Path: path, Revision: rev, LocalOnly: true}) {
		t.Fatal(result)
	}
	if note := callCollab[Note](t, s, "read_note", pathInput{result.URL}); note.Content != body {
		t.Fatal(note)
	}
	checkPreviewResult(t, s, previewInput{Path: result.URL}, previewResult{Path: path, Revision: rev, Markdown: body})
	for _, extra := range []string{"&review=1", "&note=another.md", "&token=bad"} {
		rejectSpace(t, s, "read_note", pathInput{result.URL + extra})
	}
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: new(body)})
	input := webLinkInput{SpaceID: d.SpaceID, Revision: d.Revision}
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "mu_web_link", Arguments: input})
	if err != nil || res.IsError {
		t.Fatal(res, err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{body, n.id, "temporary-web-test", "/web.db"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("unexpected link content %s", raw)
		}
	}
	space := callCollab[webLinkResult](t, s, "mu_web_link", input)
	if space != (webLinkResult{URL: base + "/app/#space=" + d.SpaceID, SpaceID: d.SpaceID, Revision: d.Revision, LocalOnly: true}) {
		t.Fatal(space)
	}
	for _, bad := range []webLinkInput{
		{}, {Path: path, SpaceID: d.SpaceID}, {Path: "unknown.md"}, {Path: "../x.md"}, {Path: "https://other.test/app/#note=other.md"},
		{SpaceID: "unknown"}, {SpaceID: d.SpaceID, Revision: rev}, {Path: path, Revision: d.Revision},
	} {
		rejectSpace(t, s, "mu_web_link", bad)
	}
	for _, bad := range []http.Handler{
		n.Handler("temporary-web-test"), withWeb("https://example.test/private-prefix/"),
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Forwarded-Host", "untrusted.example.test")
			h.ServeHTTP(w, r)
		}),
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Host = "127.0.0.1:1"
			h.ServeHTTP(w, r)
		}),
	} {
		_, session := webSession(t, bad)
		rejectSpace(t, session, "mu_web_link", input)
	}
}

func TestWebSpaceCommentAndReview(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "web.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	h, err := n.PublicHandlerWithWeb("temporary-web-test", "", http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	_, s := webSession(t, h)
	const markdown = "🌿\r\n桥和桥"
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: new(markdown)})
	get := "/v1/space?space_id=" + d.SpaceID
	const post = "/v1/space/comment"
	request := func(handler http.Handler, method, path, body, token, workspace string, cross bool, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Mu-Workspace", workspace)
		if cross {
			req.Header.Set("Origin", "https://other.test")
			req.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Access-Control-Allow-Origin") != "" || want == 200 && rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s %s", method, path, rec.Code, rec.Header(), rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	const token = "temporary-web-test"
	in := spaceCommentInput{spaceVersion: spaceVersion{d.SpaceID, d.Revision}, Quote: "桥", QuoteStart: 7, Body: "换个地点"}
	encode := func() string {
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for method, path := range map[string]string{"GET": get, "POST": post} {
		request(h, method, path, encode(), "wrong", n.id, false, 401)
		request(h, method, path, encode(), token, "", false, 412)
		request(h, method, path, encode(), token, "other", false, 412)
		request(n.Handler(token), method, path, encode(), token, n.id, false, 404)
	}
	request(h, "POST", post, encode(), token, n.id, true, 403)
	request(h, "GET", get, "", token, n.id, true, 403)
	request(h, "PUT", get, encode(), token, n.id, false, 405)
	request(h, "GET", "/v1/space?space_id=missing", "", token, n.id, false, 404)
	request(h, "GET", get+"&space_id=other", "", token, n.id, false, 400)
	comment := func(body string, status int) []byte {
		t.Helper()
		return request(h, "POST", post, body, token, n.id, false, status)
	}
	comment(encode()+"{}", 400)
	comment(strings.TrimSuffix(encode(), "}")+`,"markdown":"unapproved"}`, 400)
	in.QuoteStart = 6
	comment(encode(), 400)
	in.QuoteStart = 7
	var saved spaceCommentResult
	if err = json.Unmarshal(comment(encode(), 200), &saved); err != nil || saved.Event.ID == "" || saved.Event.Author != collab.AuthorUser || saved.Revision == d.Revision {
		t.Fatal(saved, err)
	}
	comment(encode(), 412)
	in.Revision = saved.Revision
	comment(encode(), 409)
	in.ID = saved.Event.ID
	in.Version = 42
	comment(encode(), 409)
	in.Version = saved.Event.Version
	in.Body = "改成码头"
	if err = json.Unmarshal(comment(encode(), 200), &saved); err != nil || saved.Event.Version != 1 {
		t.Fatal(saved, err)
	}
	current := callCollab[editResult](t, s, "mu_space_read", spaceReadInput{SpaceID: d.SpaceID})
	if len(current.Events) != 1 || current.Events[0].Body != in.Body || current.Revision != saved.Revision {
		t.Fatal(current)
	}
	rejectSpace(t, s, "mu_web_link", webLinkInput{SpaceID: d.SpaceID, Revision: d.Revision})
	hidden := callCollab[editResult](t, s, "mu_edit", editInput{SpaceID: d.SpaceID})
	if len(hidden.Events) != 0 {
		t.Fatal(hidden)
	}
	refs := []collab.CommentRef{{ID: saved.Event.ID, Version: saved.Event.Version}}
	selected := callCollab[editResult](t, s, "mu_edit", editInput{SpaceID: d.SpaceID, Revision: current.Revision, Comments: refs})
	if !reflect.DeepEqual(selected, current) {
		t.Fatal(selected, current)
	}
	p := callCollab[reviewResult](t, s, "mu_propose", reviewInput{SpaceID: d.SpaceID, Revision: selected.Revision, Quote: in.Quote, QuoteStart: in.QuoteStart, Replacement: new("码头"), Summary: "改地点", Comments: refs})
	before := request(h, "GET", get+"&known_revision="+selected.Revision, "", token, n.id, false, 200)
	if !bytes.Contains(before, []byte(`"unchanged":true`)) || bytes.Contains(before, []byte("markdown")) {
		t.Fatalf("premature write: %s", before)
	}
	accepted := callCollab[acceptResult](t, s, "mu_apply_proposal", applyInput{p.ProposalID, true})
	var after editResult
	if err = json.Unmarshal(request(h, "GET", get, "", token, n.id, false, 200), &after); err != nil || after.Markdown != "🌿\r\n桥和码头" || after.Revision != accepted.Revision || len(after.Events) != 2 || !after.Events[0].Addressed {
		t.Fatal(after, err)
	}
	if m, err := n.manifest(); err != nil || len(m.Notes)+len(m.EventRevisions) != 0 {
		t.Fatal("web space entered library", m, err)
	}
}

func TestWebNoteReview(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	h, err := n.PublicHandlerWithWeb("temporary-web-test", "", http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	_, s := webSession(t, h)
	const path = "项目/桥 & 路.md"
	const markdown = "🌿\r\n桥桥"
	old := callCollab[revisionResult](t, s, "write_note", writeInput{Path: path, Content: "private history"})
	current := callCollab[revisionResult](t, s, "write_note", writeInput{Path: path, Content: markdown, Revision: old.Revision})
	query := "/v1/space?path=" + url.QueryEscape(path)
	request := func(route string, body any, status int, out any) {
		t.Helper()
		method := "GET"
		var raw []byte
		if body != nil {
			method = "POST"
			raw, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, route, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer temporary-web-test")
		req.Header.Set("Mu-Workspace", n.id)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), "private history") {
			t.Fatalf("%s: %d %s", route, rec.Code, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	type snapshot struct {
		Path, Revision, EventsRevision, Markdown string
		Events                                   []collab.Event
		Unchanged                                bool
	}
	var before, after, unchanged snapshot
	request(query+"&space_id=other", nil, 400, nil)
	request(query, nil, 200, &before)
	if before.Path != path || before.Markdown != markdown || before.Revision != current.Revision || before.EventsRevision == "" || len(before.Events) != 0 {
		t.Fatal(before)
	}
	const post = "/v1/space/comment"
	request(post, map[string]any{"path": path, "spaceId": "other", "revision": current.Revision, "quote": "桥", "quoteStart": 5, "body": "混合目标"}, 400, nil)
	// The note editor and its card both identify the second bridge at
	// position 5 with LF line endings. The original CRLF passage starts at 6.
	in := appCommentInput{Path: path, Revision: old.Revision, Quote: "桥", QuoteStart: 5, Body: "把第二处改成码头"}
	request(post, in, 412, nil)
	in.Revision = current.Revision
	var saved spaceCommentResult
	request(post, in, 200, &saved)
	if saved.Revision != current.Revision || saved.Event.ID == "" || saved.Event.QuoteStart != 5 {
		t.Fatal(saved)
	}
	request(post, in, 409, nil)
	poll := query + "&known_revision=" + before.Revision + "&known_events_revision="
	request(poll+before.EventsRevision, nil, 200, &after)
	if after.Revision != before.Revision || after.EventsRevision == before.EventsRevision || after.Markdown != markdown || len(after.Events) != 1 || !after.Events[0].OpenComment() {
		t.Fatal(after)
	}
	request(poll+after.EventsRevision, nil, 200, &unchanged)
	if !unchanged.Unchanged || unchanged.Markdown != "" || unchanged.Events != nil {
		t.Fatal(unchanged)
	}
	activity := callCollab[eventList](t, s, "mu_activity", pathInput{path})
	last := activity.Events[len(activity.Events)-1]
	if last.ID != saved.Event.ID || last.Body != in.Body || !last.OpenComment() {
		t.Fatal(last)
	}
	refs := []collab.CommentRef{{ID: last.ID, Version: last.Version}}
	proposal := callCollab[proposalResult](t, s, "propose_edit", proposalInput{Path: path, Revision: current.Revision, Quote: "桥", QuoteStart: 6, Summary: "修改第二处", Replacement: new("码头"), Comments: refs})
	if got := callCollab[Note](t, s, "read_note", pathInput{path}); got.Content != markdown || got.Revision != before.Revision {
		t.Fatal(got)
	}
	accepted := callCollab[acceptResult](t, s, "mu_accept_edit", acceptInput{
		passageInput: passageInput{Path: path, Revision: proposal.Revision, QuoteStart: proposal.QuoteStart, Before: proposal.Before},
		After:        proposal.After, Summary: proposal.Summary, Comments: refs,
	})
	request(post, in, 412, nil)
	var final snapshot
	request(poll+after.EventsRevision, nil, 200, &final)
	if final.Revision != accepted.Revision || final.Markdown != "🌿\r\n桥码头" || len(final.Events) != 2 || !final.Events[0].Addressed {
		t.Fatal(final)
	}
}
