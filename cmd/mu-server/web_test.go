package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
)

func TestOptionalWebClient(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := webClient(root); err == nil {
		t.Fatal("accepted an empty web build")
	}
	if err := root.Mkdir("fonts", 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.js", "app.css", "index.html", "sw.js", "icon.svg", "fonts/Regular.otf", "fonts/Variable.woff2", ".env", "mu.db"} {
		if err := root.WriteFile(name, []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	web, err := webClient(root)
	if err != nil {
		t.Fatal(err)
	}
	n, err := backend.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	app, err := n.PublicHandlerWithWeb("test", "https://notes.example.test", web)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, host, auth string
		status                   int
	}{
		{"GET", "/", "", "", 307}, {"GET", "/app", "", "", 307},
		{"GET", "/app/", "", "", 200}, {"HEAD", "/app/sw.js", "", "", 200},
		{"GET", "/app/fonts/Variable.woff2", "", "", 200},
		{"GET", "/app/fonts/Regular.otf", "", "", 200}, {"GET", "/app/fonts/", "", "", 404},
		{"GET", "/app/.env", "", "", 404}, {"GET", "/app/mu.db", "", "", 404},
		{"POST", "/app/app.js", "", "", 405}, {"GET", "/app/", "other.test", "", 403},
		{"GET", "/v1/notes", "", "", 401}, {"GET", "/mcp", "", "", 401},
		{"GET", "/v1/notes", "", "Bearer test", 200}, {"GET", "/application/", "", "", 401},
	} {
		r := httptest.NewRequest(tc.method, "https://notes.example.test"+tc.path, nil)
		if tc.host != "" {
			r.Host = tc.host
		}
		r.Header.Set("Authorization", tc.auth)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		if rec.Code != tc.status {
			t.Fatalf("%s %s host %q: got %d, want %d", tc.method, tc.path, tc.host, rec.Code, tc.status)
		}
		if rec.Code == http.StatusTemporaryRedirect && rec.Header().Get("Location") != "/app/" {
			t.Fatalf("unexpected redirect for %s", tc.path)
		}
		if tc.path == "/app/sw.js" && (rec.Header().Get("Content-Type") != webAssets["sw.js"] || rec.Header().Get("Cache-Control") != "no-cache") {
			t.Fatal("incorrect service worker response headers")
		}
		if tc.path == "/app/" && rec.Code == 200 && (rec.Body.String() != "index.html" || rec.Header().Get("X-Frame-Options") != "DENY") {
			t.Fatal("unexpected browser entry page or frame policy")
		}
	}
	for _, path := range []string{"/", "/app/"} {
		rec := httptest.NewRecorder()
		n.Handler("test").ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s served with web client disabled", path)
		}
	}
}
