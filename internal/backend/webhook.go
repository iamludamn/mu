package backend

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

const defaultWebhookDebounce = 2500 * time.Millisecond

var errWebhookURL = errors.New("invalid webhook URL")

// An empty path denotes the workspace default. Bolt requires a nonempty key.
func webhookKey(name string) []byte {
	if name == "" {
		return []byte{0}
	}
	return []byte(name)
}

func (n *Notebook) setWebhook(name string, binding collab.WebhookBinding) error {
	if name != "" {
		if err := store.ValidateNotePath(name); err != nil {
			return err
		}
	}
	binding.URL = strings.TrimSpace(binding.URL)
	if binding.URL != "" && cloud.ValidateEndpointURL(binding.URL) != nil {
		return errWebhookURL
	}
	return n.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(webhooks)
		key := webhookKey(name)
		if binding.URL == "" {
			return b.Delete(key)
		}
		binding.UpdatedAt = time.Now().UTC()
		data, err := json.Marshal(binding)
		if err != nil {
			return err
		}
		return b.Put(key, data)
	})
}

func (n *Notebook) webhookBinding(name string, fallback bool) (collab.WebhookBinding, error) {
	var binding collab.WebhookBinding
	err := n.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(webhooks)
		data := b.Get(webhookKey(name))
		if data == nil && fallback {
			data = b.Get(webhookKey(""))
		}
		if data == nil {
			return nil
		}
		return json.Unmarshal(data, &binding)
	})
	return binding, err
}

type webhookPayload struct {
	EventID     string        `json:"eventId"`
	Workspace   string        `json:"workspace"`
	NotePath    string        `json:"notePath"`
	Author      collab.Author `json:"author"`
	Count       int           `json:"count"`
	LatestQuote string        `json:"latestQuote"`
	LatestBody  string        `json:"latestBody"`
	Timestamp   time.Time     `json:"timestamp"`
}

type webhookBatch struct {
	timer  *time.Timer
	latest collab.Event
	count  int
}

type webhookNotifier struct {
	notebook *Notebook
	debounce time.Duration
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	batches  map[string]*webhookBatch
	sending  sync.WaitGroup
}

func newWebhookNotifier(n *Notebook, debounce time.Duration) *webhookNotifier {
	ctx, cancel := context.WithCancel(context.Background())
	return &webhookNotifier{notebook: n, debounce: debounce, ctx: ctx, cancel: cancel, batches: make(map[string]*webhookBatch)}
}

func (d *webhookNotifier) enqueue(name string, added []collab.Event) {
	var batch webhookBatch
	for _, ev := range added {
		if ev.Kind == collab.KindComment && ev.Author == collab.AuthorUser {
			batch.add(ev)
		}
	}
	if batch.count == 0 {
		return
	}
	binding, err := d.notebook.webhookBinding(name, true)
	if err != nil {
		log.Printf("Mu webhook: read binding failed: %v", err)
		return
	}
	if binding.URL == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil {
		return
	}
	d.schedule(name, &batch)
}

// schedule is called while mu is held.
func (d *webhookNotifier) schedule(name string, batch *webhookBatch) {
	if previous := d.batches[name]; previous != nil {
		previous.timer.Stop()
		batch.add(previous.latest)
		batch.count += previous.count - 1
	}
	d.batches[name] = batch
	batch.timer = time.AfterFunc(d.debounce, func() { d.dispatch(name, batch) })
}

func (d *webhookNotifier) move(from, to string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if batch := d.batches[from]; batch != nil {
		batch.timer.Stop()
		delete(d.batches, from)
		d.schedule(to, &webhookBatch{latest: batch.latest, count: batch.count})
	}
}

func (d *webhookNotifier) drop(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if batch := d.batches[name]; batch != nil {
		batch.timer.Stop()
		delete(d.batches, name)
	}
}

func (b *webhookBatch) add(ev collab.Event) {
	if b.count == 0 || ev.CreatedAt.After(b.latest.CreatedAt) ||
		ev.CreatedAt.Equal(b.latest.CreatedAt) && ev.ID > b.latest.ID {
		b.latest = ev
	}
	b.count++
}

func (d *webhookNotifier) close() {
	d.mu.Lock()
	d.cancel()
	for _, batch := range d.batches {
		batch.timer.Stop()
	}
	clear(d.batches)
	d.mu.Unlock()
	d.sending.Wait()
}

func (d *webhookNotifier) dispatch(name string, batch *webhookBatch) {
	d.notebook.mutations.Lock()
	d.mu.Lock()
	if d.batches[name] != batch {
		d.mu.Unlock()
		d.notebook.mutations.Unlock()
		return
	}
	delete(d.batches, name)
	d.sending.Add(1)
	d.mu.Unlock()
	defer d.sending.Done()

	binding, err := d.notebook.webhookBinding(name, true)
	d.notebook.mutations.Unlock()
	if err != nil {
		log.Printf("Mu webhook: read binding failed: %v", err)
		return
	}
	if binding.URL == "" {
		return
	}
	if err := d.send(name, batch, binding); err != nil && d.ctx.Err() == nil {
		// Transport errors can contain a private callback URL.
		log.Printf("Mu webhook delivery for %q failed: %v", name, err)
	}
}

var webhookClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (d *webhookNotifier) send(name string, batch *webhookBatch, binding collab.WebhookBinding) error {
	ev := batch.latest
	body, err := json.Marshal(webhookPayload{
		EventID: ev.ID, Workspace: d.notebook.id, NotePath: name, Author: ev.Author, Count: batch.count,
		LatestQuote: ev.Quote, LatestBody: ev.Body, Timestamp: ev.CreatedAt,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(d.ctx, http.MethodPost, binding.URL, bytes.NewReader(body))
	if err != nil {
		return errWebhookURL
	}
	req.Header.Set("Content-Type", "application/json")
	if binding.Secret != "" {
		mac := hmac.New(sha256.New, []byte(binding.Secret))
		mac.Write(body)
		req.Header.Set("X-Mu-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := webhookClient.Do(req)
	if err != nil {
		return errors.New("HTTP request failed")
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return errors.New(resp.Status)
	}
	return nil
}
