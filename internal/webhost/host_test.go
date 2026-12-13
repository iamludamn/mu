package webhost

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/webrpc"
	"github.com/iamludamn/mu/internal/webworkspace"
)

func TestWorkspaceLaunchBoundary(t *testing.T) {
	const host = "127.0.0.1:4321"
	handler := routes(nil, host, "/private/", fstest.MapFS{
		"index.html":     {Data: []byte("Mu")},
		"fonts/face.otf": {Data: []byte("font")},
	})
	for _, test := range []struct {
		method, path, host, origin, contentType string
		want                                    int
	}{
		{"GET", "/private/", host, "", "", 200},
		{"GET", "/private/fonts", host, "", "", 404},
		{"GET", "/private/index.html", "unrelated.test", "", "", 404},
		{"GET", "/rpc", host, "", "", 404},
		{"GET", "/private/rpc", host, "", "", 405},
		{"POST", "/private/rpc", host, "https://unrelated.test", "application/json", 403},
		{"POST", "/private/rpc", host, "", "text/plain", 403},
		{"POST", "/private/rpc", host, "http://" + host, "application/json", 400},
	} {
		r := httptest.NewRequest(test.method, "http://"+test.host+test.path, strings.NewReader("{"))
		r.Header.Set("Content-Type", test.contentType)
		r.Header.Set("Origin", test.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.want {
			t.Errorf("%s %s got %d, want %d", test.method, test.path, w.Code, test.want)
		}
	}
}

func TestRemoteImageDeliveredAsInertBytes(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("forwarded a browser cookie")
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "arbitrary image host content")
	}))
	defer source.Close()
	r := httptest.NewRequest("GET", "http://localhost/private/image?url="+source.URL, nil)
	r.Header.Set("Cookie", "other=private")
	w := httptest.NewRecorder()
	imageResponse(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/octet-stream" ||
		w.Header().Get("Content-Disposition") != "attachment" || w.Body.String() != "arbitrary image host content" {
		t.Errorf("image response %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}

func TestSVGIsDeliveredAsAnImageOnlyToImageElements(t *testing.T) {
	for _, tc := range []struct{ destination, want string }{
		{"image", "image/svg+xml"}, {"document", "application/octet-stream"}, {"", "application/octet-stream"},
	} {
		r := httptest.NewRequest("GET", "http://localhost/attachment", nil)
		r.Header.Set("Sec-Fetch-Dest", tc.destination)
		w := httptest.NewRecorder()
		imageHeaders(w, r, true)
		if h := w.Header(); h.Get("Content-Type") != tc.want || h.Get("Content-Disposition") != "attachment" ||
			h.Get("Content-Security-Policy") != "sandbox; default-src 'none'" {
			t.Errorf("unexpected response for %q: %v", tc.destination, h)
		}
	}
}

func TestDesktopTimelineShowsPlainAgentReplies(t *testing.T) {
	timelines, err := collab.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer timelines.Close()
	ws := &webworkspace.Workspace{Timelines: timelines}
	const raw = "**完成**\n`foo_bar`"
	for _, author := range []collab.Author{collab.AuthorAgent, collab.AuthorUser} {
		if _, err := timelines.Append("draft.md", collab.Event{Kind: collab.KindComment, Author: author, Body: raw}); err != nil {
			t.Fatal(err)
		}
	}
	value, err := operation(t.Context(), ws, webrpc.Request{Op: "timeline.events", Data: []byte(`{"Path":"draft.md"}`)})
	if err != nil {
		t.Fatal(err)
	}
	events := value.([]collab.Event)
	if len(events) != 2 {
		t.Fatalf("events: %+v", events)
	}
	for _, ev := range events {
		want := raw
		if ev.Author == collab.AuthorAgent {
			want = "完成\nfoo_bar"
		}
		if ev.Body != want {
			t.Fatalf("display: %+v", ev)
		}
	}
	pending, err := timelines.PendingPush("draft.md")
	if err != nil || len(pending) != 2 || pending[0].Body != raw || pending[1].Body != raw {
		t.Fatalf("changed sync data: %+v %v", pending, err)
	}
}
