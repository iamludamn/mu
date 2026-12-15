// Package cloud synchronizes a local Markdown workspace with a Mu backend.
package cloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iamludamn/mu/internal/store"
)

const MaxNoteBytes = 16 << 20

type Manifest struct {
	Workspace      string            `json:"workspace"`
	Notes          map[string]string `json:"notes"`
	EventRevisions map[string]string `json:"eventRevisions"`
}

func Revision(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

type Client struct {
	Endpoint  string
	token     string
	migration Migration
}

func (c *Client) Migration() Migration { return c.migration }

func endpointURL(endpoint string) (string, error) {
	u, err := validateEndpointURL(endpoint)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func validateEndpointURL(endpoint string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("enter a server URL without credentials, query or fragment")
	}
	loopback := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(loopback && u.Scheme == "http") {
		return nil, errors.New("use HTTPS for remote servers")
	}
	return u, nil
}

func NewClient(endpoint, token string) (*Client, error) {
	return NewMigratingClient(endpoint, token, Migration{})
}

func NewMigratingClient(endpoint, token string, migration Migration) (*Client, error) {
	endpoint, err := endpointURL(endpoint)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("enter a bearer token")
	}
	if migration != (Migration{}) {
		migration.From, err = endpointURL(migration.From)
		if err != nil || migration.From == endpoint || strings.TrimSpace(migration.Workspace) == "" || strings.ContainsRune(migration.Workspace, 0) {
			return nil, errors.New("migration requires a distinct previous server URL and the original workspace ID")
		}
	}
	return &Client{Endpoint: endpoint, token: token, migration: migration}, nil
}

var transport = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c *Client) request(ctx context.Context, method, route, workspace, base string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Endpoint+route, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if workspace != "" {
		req.Header.Set("Mu-Workspace", workspace)
	}
	if method == http.MethodPut || method == http.MethodDelete {
		if base == "" {
			req.Header.Set("If-None-Match", "*")
		} else {
			req.Header.Set("If-Match", `"`+base+`"`)
		}
	}
	resp, err := transport.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("Mu server returned %s", resp.Status)
	}
	return resp, nil
}

func (c *Client) manifest(ctx context.Context) (Manifest, error) {
	var m Manifest
	resp, err := c.request(ctx, "GET", "/v1/notes", "", "", nil)
	if err != nil {
		return m, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return m, err
	}
	if m.Workspace == "" || m.Notes == nil {
		return m, errors.New("invalid cloud manifest")
	}
	for name, rev := range m.Notes {
		if err := store.ValidateNotePath(name); err != nil {
			return m, err
		}
		if raw, err := hex.DecodeString(rev); err != nil || len(raw) != sha256.Size {
			return m, errors.New("invalid note revision")
		}
	}
	return m, nil
}

func noteRoute(name string) string { return "/v1/note?path=" + url.QueryEscape(name) }

func (c *Client) download(ctx context.Context, name, workspace, rev string) (string, error) {
	resp, err := c.request(ctx, "GET", noteRoute(name), workspace, "", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxNoteBytes+1))
	if err != nil {
		return "", err
	}
	body := string(data)
	if len(data) > MaxNoteBytes || !utf8.Valid(data) || Revision(body) != rev {
		return "", errors.New("cloud content differs from the manifest; retry sync")
	}
	return body, nil
}

func (c *Client) change(ctx context.Context, name, workspace, base string, text *string) error {
	method := http.MethodDelete
	var body io.Reader
	if text != nil {
		if len(*text) > MaxNoteBytes {
			return errors.New("note exceeds 16 MiB")
		}
		method, body = http.MethodPut, strings.NewReader(*text)
	}
	resp, err := c.request(ctx, method, noteRoute(name), workspace, base, body)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// MCPHTTPClient limits the profile credential to this notebook's MCP endpoint.
func (c *Client) MCPHTTPClient() *http.Client {
	return &http.Client{Timeout: transport.Timeout, CheckRedirect: transport.CheckRedirect, Transport: mcpTransport{c}}
}

type mcpTransport struct{ client *Client }

func (t mcpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != t.client.Endpoint+"/mcp" {
		return nil, errors.New("unexpected Mu MCP endpoint")
	}
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+t.client.token)
	return http.DefaultTransport.RoundTrip(req)
}

// NoteRevision checks the server's current content after a share-triggered sync.
func (c *Client) NoteRevision(ctx context.Context, path string) (string, error) {
	m, err := c.manifest(ctx)
	if err != nil {
		return "", err
	}
	return m.Notes[path], nil
}

// Reveal is a transient scroll request for an already open revision.
type Reveal struct {
	ID     string `json:"id,omitempty"`
	From   int    `json:"from"`
	Length int    `json:"length"`
}

func (c *Client) WaitReveal(ctx context.Context, workspace, key, ack string) (Reveal, error) {
	var out Reveal
	route := "/v1/reveal?key=" + url.QueryEscape(key) + "&ack=" + url.QueryEscape(ack)
	resp, err := c.request(ctx, http.MethodGet, route, workspace, "", nil)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}
