package webhost

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDesktopLink(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LocalAppData", dir)
	const endpoint = "https://example.test"
	const path = "项目/a +#%.md"
	file, err := linkFile(dir, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	handler, cleanup, err := publishLinks(http.NotFoundHandler(), file, server.Listener.Addr().String(), "/private/", func(p string) bool { return p == path })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	server.Config.Handler = handler
	server.Start()
	if info, err := os.Stat(file); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("expected private address file", err)
	}
	for _, p := range []string{"../bad.md", "missing.md"} {
		if _, err := DesktopLink(t.Context(), dir, endpoint, p); err == nil {
			t.Fatal(p)
		}
	}
	if _, err := DesktopLink(t.Context(), dir, endpoint+"2", path); err == nil {
		t.Fatal("wrong notebook")
	}
	address, err := DesktopLink(t.Context(), dir, endpoint, path)
	if err != nil || !strings.HasPrefix(address, server.URL+"/open/") || strings.Contains(address, "private") {
		t.Fatal("bad link", err)
	}
	open := func(navigate bool, code int) {
		t.Helper()
		req := httptest.NewRequest("GET", address, nil)
		if navigate {
			req.Header.Set("Sec-Fetch-Mode", "navigate")
			req.Header.Set("Sec-Fetch-Dest", "document")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("status %d", w.Code)
		}
		if code == 303 && w.Header().Get("Location") != "/private/#note=%E9%A1%B9%E7%9B%AE%2Fa%20%2B%23%25.md" {
			t.Fatal(w.Header())
		}
	}
	open(false, 404)
	open(true, 303)
	open(true, 404)
	cleanup()
	if _, err := DesktopLink(t.Context(), dir, endpoint, path); err == nil {
		t.Fatal("stale registration")
	}
}
