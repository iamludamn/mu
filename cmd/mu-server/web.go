package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
)

var webAssets = map[string]string{
	"index.html": "text/html; charset=utf-8",
	"app.js":     "text/javascript; charset=utf-8",
	"sw.js":      "text/javascript; charset=utf-8",
	"app.css":    "text/css; charset=utf-8",
	"icon.svg":   "image/svg+xml",
}

func webClient(root *os.Root) (http.Handler, error) {
	for name := range webAssets {
		if info, err := root.Stat(name); err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("missing standalone web asset %s in %s", name, root.Name())
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/app" {
			http.Redirect(w, r, "/app/", http.StatusTemporaryRedirect)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/app/")
		if name == "" {
			name = "index.html"
		}
		contentType := webAssets[name]
		if font, ok := strings.CutPrefix(name, "fonts/"); ok && fs.ValidPath(font) &&
			!strings.ContainsAny(font, "/\\") && !strings.HasPrefix(font, ".") {
			switch {
			case strings.HasSuffix(font, ".otf"):
				contentType = "font/otf"
			case strings.HasSuffix(font, ".woff2"):
				contentType = "font/woff2"
			}
		}
		if contentType == "" {
			http.NotFound(w, r)
			return
		}
		file, err := root.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		// Asset names are stable across builds. Revalidate all of them so a
		// service worker update can reliably cache a matching set of files.
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", contentType)
		http.ServeContent(w, r, name, info.ModTime(), file)
	}), nil
}
