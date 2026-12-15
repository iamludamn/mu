package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

type webOriginKey struct{}

// Without an explicit public URL, never turn a proxy's Host, forwarding headers,
// a desktop helper address or the stdio configuration into a share link.
func directLoopback(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if !ok || !local.IP.IsLoopback() || err != nil || !net.ParseIP(peer).IsLoopback() {
		return false
	}
	for _, key := range []string{"Forwarded", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-For"} {
		if r.Header.Get(key) != "" {
			return false
		}
	}
	return r.Host == local.String() || strings.EqualFold(r.Host, "localhost:"+strconv.Itoa(local.Port))
}

type webLinkInput struct {
	Path     string `json:"path,omitempty" jsonschema:"Existing notebook-relative path or share URL. Omit space_id."`
	SpaceID  string `json:"space_id,omitempty" jsonschema:"Existing chat document from mu_edit. Omit path."`
	Revision string `json:"revision,omitempty" jsonschema:"If supplied, must still be current. The URL opens the live document."`
}

type webLinkResult struct {
	URL       string `json:"url"`
	Path      string `json:"path,omitempty"`
	SpaceID   string `json:"spaceId,omitempty"`
	Revision  string `json:"revision"`
	LocalOnly bool   `json:"localOnly"`
}

func (n *Notebook) addWebLink(s *mcp.Server, forward mcp.ToolHandler) {
	addTool(s, forward, &mcp.Tool{
		Name:        "mu_web_link",
		Description: "Get a live Mu Web URL for one existing note (path) or chat document (space_id). For a requested T3 side preview check preview_status first, then use preview_open with this URL if available and reachable. localOnly requires the browser on the server machine. The browser needs its own Cloud sync login. Never add credentials. Comments on these review links appear in the matching chat card. The web page cannot send a chat message. To hand comments to the agent use mu_edit (space_id) or preview_note (path) with display_mode fullscreen and wait for the reader's message.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in webLinkInput) (*mcp.CallToolResult, webLinkResult, error) {
		var out webLinkResult
		base, _ := ctx.Value(webOriginKey{}).(string)
		if base == "" {
			return nil, out, errors.New("Mu Web needs an enabled web client and a configured HTTPS origin without a path or direct loopback connection; use the Mu chat card instead")
		}
		err := n.db.View(func(tx *bolt.Tx) error {
			doc, err := source(tx, in.Path, in.SpaceID, in.Revision, false)
			out.Revision = doc.Revision
			return err
		})
		if err != nil {
			return nil, webLinkResult{}, err
		}
		u, err := url.Parse(base)
		if err != nil {
			return nil, webLinkResult{}, errors.New("invalid Mu Web address")
		}
		out.LocalOnly = strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
		out.Path, out.SpaceID = in.Path, in.SpaceID
		out.URL = strings.TrimRight(base, "/") + "/app/#"
		if in.SpaceID != "" {
			out.URL += "space=" + url.QueryEscape(in.SpaceID)
		} else {
			out.URL += "note=" + strings.ReplaceAll(url.QueryEscape(in.Path), "+", "%20") + reviewSuffix
		}
		return textContent(fmt.Sprintf("%s\nrevision=%s localOnly=%t", out.URL, out.Revision, out.LocalOnly)), out, nil
	})
}

// Read the note and its comments from the same transaction. Unlike a chat
// document, the note revision covers only the Markdown. Do not include update
// snapshots or mark any comments read when showing a web review.
func (n *Notebook) webNote(path, known, knownEvents string) (any, error) {
	if err := store.ValidateNotePath(path); err != nil {
		return nil, err
	}
	var out any
	err := n.db.View(func(tx *bolt.Tx) error {
		key := []byte(path)
		rev := string(tx.Bucket(revisions).Get(key))
		if rev == "" {
			return fs.ErrNotExist
		}
		eventsRev := string(tx.Bucket(eventRevisions).Get(key))
		if eventsRev == "" {
			eventsRev = cloud.Revision("[]")
		}
		if known == rev && knownEvents == eventsRev {
			out = map[string]any{"path": path, "revision": rev, "eventsRevision": eventsRev, "unchanged": true}
			return nil
		}
		items, err := readEvents(tx, key)
		if err != nil {
			return err
		}
		comments := []collab.Event{}
		for _, e := range items {
			if e.Kind == collab.KindComment {
				comments = append(comments, e)
			}
		}
		out = map[string]any{"path": path, "revision": rev, "eventsRevision": eventsRev, "markdown": string(tx.Bucket(notes).Get(key)), "events": comments}
		return nil
	})
	return out, err
}

// The standalone review page may read or annotate exactly one document.
// Neither endpoint participates in cross-origin sync or writes Markdown.
func (n *Notebook) spaceHTTP(w http.ResponseWriter, r *http.Request) {
	// CrossOriginProtection covers unsafe methods. Also reject a cross-site
	// browser read before loading the document.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		http.Error(w, "same origin required", http.StatusForbidden)
		return
	}
	if r.Header.Get("Mu-Workspace") != n.id {
		apiError(w, errStale)
		return
	}
	var out any
	var err error
	if r.Method == http.MethodPost {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "expected JSON", http.StatusUnsupportedMediaType)
			return
		}
		var in struct {
			appCommentInput
			SpaceID string `json:"spaceId"`
		}
		// The quote and the comment are each at most 128 KiB before JSON escaping.
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF ||
			(in.Path == "") == (in.SpaceID == "") || in.QuoteStart < 1 || in.Quote == "" ||
			len(in.Body) > previewLimit || len(in.Quote) > previewLimit || (in.ID == "" && in.Version != 0) {
			http.Error(w, "invalid comment", http.StatusBadRequest)
			return
		}
		if in.Path != "" {
			var ev collab.Event
			ev, err = n.appComment(in.appCommentInput)
			out = spaceCommentResult{Revision: in.Revision, commentResult: commentResult{Event: ev}}
		} else {
			out, err = n.spaceComment(spaceCommentInput{
				spaceVersion: spaceVersion{SpaceID: in.SpaceID, Revision: in.Revision},
				ID:           in.ID, Version: in.Version, Body: in.Body, Quote: in.Quote, QuoteStart: in.QuoteStart,
			})
		}
	} else {
		q, parseErr := url.ParseQuery(r.URL.RawQuery)
		if parseErr != nil || len(q["space_id"])+len(q["path"]) != 1 || (q.Get("path") == "" && q.Get("space_id") == "") {
			http.Error(w, "one path or space_id is required", http.StatusBadRequest)
			return
		}
		if q.Has("path") {
			out, err = n.webNote(q.Get("path"), q.Get("known_revision"), q.Get("known_events_revision"))
		} else {
			out, err = n.spaceRead(spaceReadInput{SpaceID: q.Get("space_id"), KnownRevision: q.Get("known_revision")})
		}
	}
	if err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
