package backend

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
)

func (n *Notebook) Handler(token string) http.Handler {
	return n.handler(token, nil, nil)
}

// Only the notebook sync protocol supports cross-origin browser clients.
// Each actual request still requires its explicit bearer token.
var browserSyncMethods = map[string]string{
	"/v1/reveal": "GET", "/v1/notes": "GET, HEAD", "/v1/note": "GET, PUT, DELETE", "/v1/rename": "POST", "/v1/updates": "GET",
}

func (n *Notebook) handler(token string, publicURL *url.URL, web http.Handler) http.Handler {
	var publicHost, endpoint string
	if publicURL != nil {
		publicHost, endpoint = httpsAuthority(publicURL.Host), publicURL.String()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/notes", func(w http.ResponseWriter, r *http.Request) {
		m, err := n.manifest()
		if err != nil {
			apiError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			cloud.Manifest
			Updates bool `json:"updates"`
		}{m, true})
	})
	mux.HandleFunc("GET /v1/reveal", n.waitReveal)
	mux.HandleFunc("/v1/note", n.noteHTTP)
	mux.HandleFunc("/v1/events", n.eventsHTTP)
	mux.HandleFunc("GET /v1/updates", n.updatesHTTP)
	mux.HandleFunc("POST /v1/rename", n.renameHTTP)
	if web != nil {
		mux.HandleFunc("GET /v1/space", n.spaceHTTP)
		mux.HandleFunc("POST /v1/space/comment", n.spaceHTTP)
	}
	// The standalone browser uses a same-origin connection at /app/.
	// Never transfer a proxy path prefix to chat or guess a different base.
	canLinkWeb := web != nil && (publicURL == nil || publicURL.EscapedPath() == "" || publicURL.EscapedPath() == "/")
	mux.Handle("/mcp", n.mcpHandler(endpoint, canLinkWeb))
	protection := http.NewCrossOriginProtection()
	for path := range browserSyncMethods {
		protection.AddInsecureBypassPattern(path)
	}
	return protection.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if publicHost != "" && !trustedHost(r.Host, publicHost) {
			http.Error(w, "invalid Host", http.StatusForbidden)
			return
		}
		if web != nil && (r.URL.Path == "/" || r.URL.Path == "/app" || strings.HasPrefix(r.URL.Path, "/app/")) {
			web.ServeHTTP(w, r)
			return
		}
		if methods := browserSyncMethods[r.URL.Path]; methods != "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Expose-Headers", "ETag")
			if r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != "" {
				w.Header().Set("Access-Control-Allow-Methods", methods)
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, If-Match, If-None-Match, Mu-Workspace")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Mu"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

func apiError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, errUnknownSpace):
		status = http.StatusNotFound
	case errors.Is(err, errStale), errors.Is(err, errDraftChanged):
		status = http.StatusPreconditionFailed
	case errors.Is(err, store.ErrPath), errors.Is(err, store.ErrNote), errors.Is(err, collab.ErrEvent), errors.Is(err, errQuote):
		status = http.StatusBadRequest
	case errors.Is(err, errShape), errors.Is(err, collab.ErrCommentChanged):
		status = http.StatusConflict
	case errors.Is(err, errSize), errors.Is(err, errSpaceFull):
		status = http.StatusRequestEntityTooLarge
	}
	http.Error(w, http.StatusText(status), status)
}

func (n *Notebook) noteHTTP(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if id := r.Header.Get("Mu-Workspace"); id != "" && id != n.id {
		apiError(w, errStale)
		return
	}
	switch r.Method {
	case "GET":
		note, err := n.read(name)
		if err != nil {
			apiError(w, err)
			return
		}
		w.Header().Set("ETag", strconv.Quote(note.Revision))
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		io.WriteString(w, note.Content)
	case "PUT", "DELETE":
		match, none := r.Header.Get("If-Match"), r.Header.Get("If-None-Match")
		var base string
		switch {
		case match != "" && none == "" && len(match) == 66 && strings.HasPrefix(match, "\"") && strings.HasSuffix(match, "\""):
			base = match[1 : len(match)-1]
		case r.Method == "PUT" && none == "*" && match == "":
		default:
			http.Error(w, "a note revision is required", http.StatusPreconditionRequired)
			return
		}
		var body *string
		if r.Method == "PUT" {
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cloud.MaxNoteBytes))
			if err != nil {
				var limit *http.MaxBytesError
				if errors.As(err, &limit) {
					apiError(w, errSize)
				} else {
					http.Error(w, "invalid body", 400)
				}
				return
			}
			s := string(b)
			body = &s
		}
		rev, err := n.change(name, base, body)
		if err != nil {
			apiError(w, err)
			return
		}
		if rev != "" {
			w.Header().Set("ETag", strconv.Quote(rev))
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
