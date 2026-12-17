package webhost

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webworkspace"
)

// Only the desktop instance using the bridge's sync profile publishes a
// rendezvous address. It is separate from the browser's RPC capability.
func linkFile(dir, endpoint string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	if real, e := filepath.EvalSymlinks(dir); e == nil {
		dir = real
	}
	return filepath.Join(cache, "Mu", fmt.Sprintf("desktop-%x", sha256.Sum256([]byte(filepath.Clean(dir)+"\x00"+endpoint)))), nil
}

func (h *Host) enableLinks(ws *webworkspace.Workspace, host, prefix string) error {
	c := ws.State().Cloud
	if c.Profile == "" || !c.Connected {
		return nil
	}
	file, err := linkFile(ws.Files.Dir(), c.Profile)
	if err != nil {
		return err
	}
	ready := func(path string) bool {
		if _, err := ws.Files.StatNote(path); err == nil {
			ws.RequestSync()
			return true
		}
		// A new remote note may not yet be present on disk.
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		ws.SyncNow(ctx, "")
		_, err := ws.Files.StatNote(path)
		return err == nil
	}
	handler, cleanup, err := publishLinks(h.server.Handler, file, host, prefix, ready)
	if err != nil {
		return err
	}
	h.server.Handler, h.cleanup = handler, cleanup
	return nil
}

type ticket struct {
	path    string
	expires time.Time
}

func publishLinks(next http.Handler, file, host, prefix string, ready func(string) bool) (http.Handler, func(), error) {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return nil, nil, err
	}
	mint := "/issue/" + rand.Text()
	address := "http://" + host + mint
	f, err := os.CreateTemp(filepath.Dir(file), "link-*")
	if err != nil {
		return nil, nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(address)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		if b, _ := os.ReadFile(file); string(b) == address {
			os.Remove(file)
		}
	}
	var mu sync.Mutex
	pending := map[string]ticket{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || (r.URL.Path != mint && !strings.HasPrefix(r.URL.Path, "/open/")) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == mint {
			if r.Method != "POST" || r.Header.Get("Origin") != "" || r.Header.Get("X-Mu-Bridge") != "1" {
				http.NotFound(w, r)
				return
			}
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
			if err != nil || store.ValidateNotePath(string(b)) != nil || !ready(string(b)) {
				http.NotFound(w, r)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			now := time.Now()
			for id, t := range pending {
				if !now.Before(t.expires) {
					delete(pending, id)
				}
			}
			if len(pending) >= 4096 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			id := rand.Text()
			pending[id] = ticket{string(b), now.Add(15 * time.Minute)}
			io.WriteString(w, id)
			return
		}
		// Link previews and subresource requests must not consume a navigation.
		if r.Method != "GET" || r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Sec-Fetch-Dest") != "document" || r.Header.Get("Sec-Purpose") != "" || r.Header.Get("Purpose") != "" {
			http.NotFound(w, r)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/open/")
		mu.Lock()
		t, ok := pending[id]
		delete(pending, id)
		mu.Unlock()
		if !ok || !time.Now().Before(t.expires) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Location", prefix+"#note="+strings.ReplaceAll(url.QueryEscape(t.path), "+", "%20"))
		w.WriteHeader(http.StatusSeeOther)
	})
	return handler, cleanup, nil
}

var unavailable = errors.New("no local browser link. Open Mu on this Mac with the matching sync profile and make sure the note has synced, then retry get_note_link")

// DesktopLink looks up the running desktop on every call, including after a restart.
func DesktopLink(ctx context.Context, dir, endpoint, path string) (string, error) {
	file, err := linkFile(dir, endpoint)
	if err != nil {
		return "", unavailable
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", unavailable
	}
	u, err := url.Parse(string(b))
	if err != nil || u.Scheme != "http" || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || !strings.HasPrefix(u.Path, "/issue/") {
		return "", unavailable
	}
	req, err := http.NewRequestWithContext(ctx, "POST", u.String(), strings.NewReader(path))
	if err != nil {
		return "", unavailable
	}
	req.Header.Set("X-Mu-Bridge", "1")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", unavailable
	}
	defer res.Body.Close()
	id, err := io.ReadAll(io.LimitReader(res.Body, 128))
	if err != nil || res.StatusCode != 200 || len(id) < 26 || len(id) >= 128 || url.QueryEscape(string(id)) != string(id) {
		return "", unavailable
	}
	return "http://" + u.Host + "/open/" + string(id), nil
}
