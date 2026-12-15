package backend

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	bolt "go.etcd.io/bbolt"
)

// One live, visible reader must match both path and revision. No durable
// commands, document text, local editor URLs or credentials cross this channel.
type revealHub struct {
	mu      sync.Mutex
	readers map[chan cloud.Reveal]string
	acks    map[string]chan struct{}
}

type revealResult struct {
	Located bool `json:"located"`
}

func (n *Notebook) reveal(ctx context.Context, in passageInput) (revealResult, error) {
	var key string
	var target cloud.Reveal
	err := n.db.View(func(tx *bolt.Tx) error {
		raw, at, err := in.resolve(tx)
		if err != nil {
			return err
		}
		key = cloud.Revision(in.Path + "\x00" + cloud.Revision(raw))
		// CodeMirror measures UTF-16 code units with one unit per line break.
		lf := strings.NewReplacer("\r\n", "\n", "\r", "\n")
		target = cloud.Reveal{
			ID:     rand.Text(),
			From:   collab.QuoteStart(lf.Replace(raw[:at])) - 1,
			Length: collab.QuoteStart(lf.Replace(in.Before)) - 1,
		}
		return nil
	})
	if err != nil {
		return revealResult{}, err
	}
	return revealResult{Located: n.readers.send(ctx, key, target)}, nil
}

func (h *revealHub) send(ctx context.Context, key string, target cloud.Reveal) bool {
	h.mu.Lock()
	var reader chan cloud.Reveal
	for c, k := range h.readers {
		if k != key {
			continue
		}
		if reader != nil {
			h.mu.Unlock()
			return false
		}
		reader = c
	}
	if reader == nil {
		h.mu.Unlock()
		return false
	}
	delete(h.readers, reader)
	if h.acks == nil {
		h.acks = make(map[string]chan struct{})
	}
	ack := make(chan struct{}, 1)
	h.acks[target.ID] = ack
	reader <- target
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.acks, target.ID); h.mu.Unlock() }()
	select {
	case <-ack:
		return true
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
	return false
}

func (n *Notebook) waitReveal(w http.ResponseWriter, r *http.Request) {
	if id := r.Header.Get("Mu-Workspace"); id != "" && id != n.id {
		apiError(w, errStale)
		return
	}
	q := r.URL.Query()
	key := q.Get("key")
	if b, err := hex.DecodeString(key); err != nil || len(b) != 32 {
		http.Error(w, "invalid reader key", 400)
		return
	}
	h := &n.readers
	c := make(chan cloud.Reveal, 1)
	h.mu.Lock()
	if h.readers == nil {
		h.readers = make(map[chan cloud.Reveal]string)
	}
	h.readers[c] = key
	if ack := h.acks[q.Get("ack")]; ack != nil {
		delete(h.acks, q.Get("ack"))
		ack <- struct{}{}
	}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.readers, c); h.mu.Unlock() }()
	select {
	case target := <-c:
		writeJSON(w, target)
	case <-r.Context().Done():
	case <-time.After(20 * time.Second):
		writeJSON(w, cloud.Reveal{})
	}
}
