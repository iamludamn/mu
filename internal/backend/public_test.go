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
