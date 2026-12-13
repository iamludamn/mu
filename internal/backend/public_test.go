package backend

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublicNotebookThroughTLSProxy(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	const authority = "notes.example.test:8443"
	handler, err := n.PublicHandler("test", "https://"+authority+"/notebook")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	for _, test := range []struct {
		host, origin, auth string
		want               int
	}{
		{authority, "", "Bearer test", 200},
		{"NOTES.example.test:8443", "", "Bearer test", 200},
		{"localhost:8787", "", "Bearer test", 200},
		{authority, "", "", 401},
		{"example.test:8443", "", "Bearer test", 403},
		{"notes.example.test", "", "Bearer test", 403},
		{authority, "https://other.example.test", "Bearer test", 403},
	} {
		req, err := http.NewRequest("POST", server.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = test.host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", test.auth)
		req.Header.Set("X-Forwarded-Host", authority)
		if test.origin != "" {
			req.Header.Set("Origin", test.origin)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != test.want || (test.want == 200 && !strings.Contains(string(b), `"serverInfo"`)) {
			t.Fatalf("host %q origin %q: %d %s %v", test.host, test.origin, resp.StatusCode, b, err)
		}
	}
	for _, address := range []string{"http://notes.test", "https://user@notes.test", "https://*.notes.test", "https://notes.test?q", "https://notes.test#secret"} {
		if _, err := n.PublicHandler("x", address); err == nil {
			t.Errorf("accepted invalid URL %q", address)
		}
	}
}

func TestBrowserNotebookSync(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	handler := n.Handler("test")
	request := func(method, path, auth string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader("# Hello\n"))
		req.Header.Set("Origin", "https://web.example.test")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	for _, tc := range []struct{ path, method string }{
		{"/v1/notes", "GET"}, {"/v1/updates", "GET"}, {"/v1/note", "PUT"}, {"/v1/note", "DELETE"}, {"/v1/rename", "POST"},
	} {
		pre := request("OPTIONS", tc.path, "", map[string]string{"Access-Control-Request-Method": tc.method,
			"Access-Control-Request-Headers": "authorization, content-type, if-match, if-none-match, mu-workspace"})
		if pre.Code != 204 || pre.Header().Get("Access-Control-Allow-Origin") != "*" || pre.Header().Get("Access-Control-Allow-Credentials") != "" ||
			!strings.Contains(pre.Header().Get("Access-Control-Allow-Methods"), tc.method) ||
			pre.Header().Get("Access-Control-Allow-Headers") != "Authorization, Content-Type, If-Match, If-None-Match, Mu-Workspace" {
			t.Fatalf("preflight %s %s: %d %#v", tc.method, tc.path, pre.Code, pre.Header())
		}
	}
	const path = "/v1/note?path=Web.md"
	for _, token := range []string{"", "wrong"} {
		if rec := request("PUT", path, token, nil); rec.Code != 401 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("expected readable unauthorized response, got %d", rec.Code)
		}
	}
	create := map[string]string{"Mu-Workspace": n.id, "If-None-Match": "*"}
	written := request("PUT", path, "test", create)
	if written.Code != 204 || written.Header().Get("ETag") == "" || written.Header().Get("Access-Control-Expose-Headers") != "ETag" {
		t.Fatalf("write: %d %#v", written.Code, written.Header())
	}
	if stale := request("PUT", path, "test", create); stale.Code != 412 || stale.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected readable conflict, got %d", stale.Code)
	}
	if rec := request("DELETE", path, "test", map[string]string{"Mu-Workspace": n.id, "If-Match": written.Header().Get("ETag")}); rec.Code != 204 {
		t.Fatalf("conditional delete: %d", rec.Code)
	}
	for _, path := range []string{"/mcp", "/v1/webhook", "/v1/events"} {
		if rec := request("POST", path, "test", nil); rec.Code != 403 || rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("unexpected browser access to %s: %d", path, rec.Code)
		}
	}
}
