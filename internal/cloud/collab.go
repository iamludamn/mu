package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
)

// MaxEventRequestBytes allows two maximum-size snapshots even when every byte
// requires JSON escaping.
const MaxEventRequestBytes = 12*MaxNoteBytes + 65536

type eventList struct {
	Events []collab.Event `json:"events"`
}

func eventsRoute(path string) string { return "/v1/events?path=" + url.QueryEscape(path) }

func (c *Client) GetEvents(ctx context.Context, workspace, path string) ([]collab.Event, error) {
	resp, err := c.request(ctx, http.MethodGet, eventsRoute(path), workspace, "", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result eventList
	err = json.NewDecoder(resp.Body).Decode(&result)
	return result.Events, err
}

func (c *Client) PostEvents(ctx context.Context, workspace, path string, events []collab.Event) ([]collab.Event, error) {
	if len(events) == 0 {
		return c.GetEvents(ctx, workspace, path)
	}
	var result []collab.Event
	var payload bytes.Buffer
	payload.WriteString(`{"events":[`)
	send := func() error {
		payload.WriteString("]}")
		resp, err := c.request(ctx, http.MethodPost, eventsRoute(path), workspace, "", &payload)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var batch eventList
		if err := json.NewDecoder(resp.Body).Decode(&batch); err != nil {
			return err
		}
		result = batch.Events
		payload.Reset()
		payload.WriteString(`{"events":[`)
		return nil
	}
	const envelope = len(`{"events":[`)
	for _, ev := range events {
		raw, err := json.Marshal(ev)
		if err != nil {
			return nil, err
		}
		if len(raw)+envelope+2 > MaxEventRequestBytes {
			return nil, collab.ErrEvent
		}
		if payload.Len()+len(raw)+3 > MaxEventRequestBytes && payload.Len() > envelope {
			if err := send(); err != nil {
				return nil, err
			}
		}
		if payload.Len() > envelope {
			payload.WriteByte(',')
		}
		payload.Write(raw)
	}
	err := send()
	return result, err
}

func webhookRoute(path string) string { return "/v1/webhook?path=" + url.QueryEscape(path) }

func (c *Client) GetWebhook(ctx context.Context, workspace, path string) (collab.WebhookBinding, error) {
	var binding collab.WebhookBinding
	resp, err := c.request(ctx, http.MethodGet, webhookRoute(path), workspace, "", nil)
	if err != nil {
		return binding, err
	}
	defer resp.Body.Close()
	err = json.NewDecoder(resp.Body).Decode(&binding)
	return binding, err
}

func (c *Client) SetWebhook(ctx context.Context, workspace, path string, binding collab.WebhookBinding) error {
	method := http.MethodPut
	if binding.URL == "" {
		method = http.MethodDelete
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	resp, err := c.request(ctx, method, webhookRoute(path), workspace, "", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (c *Client) syncEvents(ctx context.Context, workspace, path, remoteRevision string, local *collab.Store) (bool, error) {
	pending, knownRevision, err := local.SyncState(path, workspace)
	if err != nil {
		return false, err
	}
	if len(pending) == 0 && (remoteRevision == "" || remoteRevision == knownRevision) {
		return false, nil
	}
	remote, err := c.PostEvents(ctx, workspace, path, pending)
	if err != nil {
		return false, err
	}
	return local.MergeSynced(path, workspace, remoteRevision, remote, pending)
}

// Sync explicit app renames before content reconciliation so deleting the old
// path cannot discard its cloud history or webhook binding.
func (c *Client) syncRenames(ctx context.Context, files *store.Store, m Manifest, base map[string]string, state syncCheckpoint, local *collab.Store, result *Result) error {
	queue, err := local.PendingRenames()
	if err != nil || len(queue) == 0 {
		return err
	}
	names, _, err := files.SyncPaths()
	if err != nil {
		return err
	}
	present := make(map[string]bool, len(names))
	for _, name := range names {
		present[name] = true
	}
	changes := map[string]string{}
	moves := map[string]CaseMove{}
	for from := range base {
		to := from
		for _, move := range queue {
			if to == move.From || strings.HasPrefix(to, move.From+"/") {
				to = move.To + strings.TrimPrefix(to, move.From)
			}
		}
		if from == to || !present[to] {
			continue
		}
		if rev := m.Notes[from]; rev != "" {
			if m.Notes[to] != "" {
				return fmt.Errorf("rename %q to %q: %w", from, to, store.ErrConflict)
			}
			moves[from] = CaseMove{To: to, Revision: rev}
		}
		// The source may already be absent after a successful request whose
		// response or subsequent local checkpoint was interrupted.
		changes[from] = to
	}
	if len(moves) > 0 {
		if err := c.renameNotes(ctx, m, moves); err != nil {
			return err
		}
		result.Pushed += len(moves)
	}
	if len(changes) > 0 {
		if err := state.movePaths(changes, base, present, m.Notes); err != nil {
			return err
		}
	}
	return local.MarkRenamesPushed(queue)
}
