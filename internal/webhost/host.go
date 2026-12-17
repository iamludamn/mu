// Package webhost serves the embedded web client and its local workspace.
// Each launch gets a new unguessable URL valid only on its loopback listener.
package webhost

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webmodel"
	"github.com/iamludamn/mu/internal/webrpc"
	"github.com/iamludamn/mu/internal/webworkspace"
)

//go:embed assets/client
var assets embed.FS

type Host struct {
	URL     string
	server  *http.Server
	cleanup func()
}

func Start(workspace *webworkspace.Workspace, address string) (*Host, error) {
	return start(workspace, address, false)
}

func StartDesktop(workspace *webworkspace.Workspace, address string) (*Host, error) {
	return start(workspace, address, true)
}

func start(workspace *webworkspace.Workspace, address string, desktop bool) (*Host, error) {
	if _, err := fs.Stat(assets, "assets/client/app.js"); err != nil {
		return nil, errors.New("browser client missing: run python3 scripts/build-web.py before building Mu")
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return nil, errors.New("the workspace must listen on a loopback IP address")
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	addr := l.Addr().String()
	prefix := "/" + rand.Text() + "/"
	files, _ := fs.Sub(assets, "assets/client")
	server := &http.Server{Handler: routes(workspace, addr, prefix, files), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	h := &Host{URL: "http://" + addr + prefix, server: server}
	if desktop {
		if err := h.enableLinks(workspace, addr, prefix); err != nil {
			log.Print("Local MCP browser links unavailable")
		}
	}
	go func() {
		if err := server.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()
	return h, nil
}

func (h *Host) Close() {
	if h.cleanup != nil {
		h.cleanup()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.server.Shutdown(ctx); err != nil {
		_ = h.server.Close()
	}
}

func routes(ws *webworkspace.Workspace, host, prefix string, files fs.FS) http.Handler {
	static := http.StripPrefix(prefix, http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		name := strings.TrimPrefix(r.URL.Path, prefix)
		switch name {
		case "rpc":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			origin := r.Header.Get("Origin")
			if typ != "application/json" || origin != "" && origin != "http://"+host || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "request not allowed", http.StatusForbidden)
				return
			}
			var req webrpc.Request
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			value, err := operation(r.Context(), ws, req)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(struct {
				Data  any
				Error *webrpc.Failure
			}{value, webrpc.EncodeError(err)})
		case "image":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			imageResponse(w, r)
		case "attachment":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			name := r.URL.Query().Get("path")
			data, err := ws.Files.ReadImage(name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			imageHeaders(w, r, strings.HasSuffix(strings.ToLower(name), ".svg"))
			_, _ = w.Write(data)
		default:
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			// Do not serve directory listings or normalize a path outside this launch.
			if name != "" && (!fs.ValidPath(name) || strings.HasSuffix(name, "/")) {
				http.NotFound(w, r)
				return
			}
			if name != "" {
				info, err := fs.Stat(files, name)
				if err != nil || info.IsDir() {
					http.NotFound(w, r)
					return
				}
			}
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' blob: data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
			if name != "" && name != "index.html" {
				w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
			}
			static.ServeHTTP(w, r)
		}
	})
}

func operation(ctx context.Context, ws *webworkspace.Workspace, req webrpc.Request) (any, error) {
	if strings.HasPrefix(req.Op, "store.") {
		value, err := webworkspace.StoreRPC(ws.Files, req.Op, req.Data)
		if err == nil && (req.Op == "store.mkdir" || req.Op == "store.rename" || req.Op == "store.delete") {
			ws.FilesChanged()
		}
		if err == nil {
			switch req.Op {
			case "store.save", "store.savePatch", "store.create", "store.rename", "store.delete", "store.finishTitle", "store.nameUntitled":
				ws.NoteSaved()
			}
		}
		return value, err
	}
	if strings.HasPrefix(req.Op, "timeline.") {
		var q webmodel.TimelineRequest
		if err := json.Unmarshal(req.Data, &q); err != nil {
			return nil, err
		}
		t := ws.Timelines
		switch req.Op {
		case "timeline.events":
			events, err := t.Events(q.Path)
			collab.FormatReplies(events)
			return events, err
		case "timeline.comment":
			return t.SaveComment(q.Path, q.Event)
		case "timeline.append":
			return t.Append(q.Path, q.Event)
		case "timeline.delete":
			return nil, t.Delete(q.Path)
		case "timeline.rename":
			return nil, t.QueueRename(q.Path, q.To)
		case "timeline.revert":
			return nil, t.SetReverted(q.Path, q.ID, q.Reverted)
		}
	}
	switch req.Op {
	case "workspace.open":
		return ws.Bootstrap(), nil
	case "workspace.poll":
		return ws.State(), nil
	case "workspace.saveSession":
		var session store.Session
		if err := json.Unmarshal(req.Data, &session); err != nil {
			return nil, err
		}
		return nil, ws.Save(session)
	case "workspace.edit":
		var edit webmodel.EditContext
		if err := json.Unmarshal(req.Data, &edit); err != nil {
			return nil, err
		}
		ws.EditContext(edit)
		return nil, nil
	case "cloud.connect":
		var q struct{ URL, Token string }
		if err := json.Unmarshal(req.Data, &q); err != nil {
			return nil, err
		}
		return ws.Connect(q.URL, q.Token)
	case "cloud.disconnect":
		return nil, ws.Disconnect()
	case "cloud.sync":
		return ws.SyncNow(ctx, "")
	case "cloud.share":
		var q struct{ Path string }
		if err := json.Unmarshal(req.Data, &q); err != nil {
			return nil, err
		}
		if err := store.ValidateNotePath(q.Path); err != nil {
			return nil, err
		}
		return ws.SyncNow(ctx, q.Path)
	}
	return nil, fmt.Errorf("unknown workspace operation %q", req.Op)
}

var imageClient = &http.Client{Timeout: 30 * time.Second}

func imageResponse(w http.ResponseWriter, r *http.Request) {
	u, err := url.Parse(r.URL.Query().Get("url"))
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		http.Error(w, "invalid image URL", 400)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", u.String(), nil)
	if err != nil {
		http.Error(w, "invalid image URL", 400)
		return
	}
	res, err := imageClient.Do(req)
	if err != nil {
		http.Error(w, "image unavailable", 502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		http.Error(w, "image unavailable", 502)
		return
	}
	const limit = 64 << 20
	if res.ContentLength > limit {
		http.Error(w, "image is too large", 413)
		return
	}
	contentType, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	imageHeaders(w, r, contentType == "image/svg+xml")
	_, _ = io.Copy(w, io.LimitReader(res.Body, limit+1))
}

// SVG decoders need an explicit image MIME. Only set it for an image subrequest;
// navigations and downloads continue to receive inert bytes.
func imageHeaders(w http.ResponseWriter, r *http.Request, svg bool) {
	contentType := "application/octet-stream"
	if svg && r.Header.Get("Sec-Fetch-Dest") == "image" {
		contentType = "image/svg+xml"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
}
