package cloud

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

type Result struct {
	Pushed, Pulled int
	Copies         []string
}

func (r Result) String() string {
	msg := fmt.Sprintf("Cloud sync · %d uploaded, %d downloaded", r.Pushed, r.Pulled)
	if len(r.Copies) > 0 {
		msg += " · Kept local edits in " + strings.Join(r.Copies, ", ")
	}
	return msg
}

// Sync checkpoints each reconciled path separately. The database lock serializes
// the app and command-line syncs for this workspace, including across processes.
func (c *Client) Sync(ctx context.Context, files *store.Store, stateFile string) (Result, error) {
	var result Result
	db, err := bolt.Open(stateFile, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return result, err
	}
	defer db.Close()
	m, err := c.manifest(ctx)
	if err != nil {
		return result, err
	}
	bucket := []byte(c.Endpoint + "\x00" + m.Workspace)
	base := map[string]string{}
	err = db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(bucket)
		if err != nil {
			return err
		}
		return b.ForEach(func(k, v []byte) error { base[string(k)] = string(v); return nil })
	})
	if err != nil {
		return result, err
	}
	local, err := files.NotePaths()
	if err != nil {
		return result, err
	}
	onDisk := make(map[string]bool, len(local))
	names := map[string]bool{}
	for _, name := range local {
		onDisk[name] = true
		names[name] = true
	}
	for name := range base {
		names[name] = true
	}
	for name := range m.Notes {
		names[name] = true
	}
	queue := slices.Sorted(maps.Keys(names))
	var failures []error
	for i := 0; i < len(queue); i++ {
		if err := ctx.Err(); err != nil {
			return result, errors.Join(append(failures, err)...)
		}
		name := queue[i]
		revision, copyName, err := c.reconcile(ctx, files, m, name, base, onDisk[name], &result)
		if copyName != "" {
			onDisk[copyName] = true
			result.Copies = append(result.Copies, copyName)
			if !names[copyName] {
				names[copyName] = true
				queue = append(queue, copyName)
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if revision == base[name] {
			continue
		}
		err = db.Update(func(tx *bolt.Tx) error {
			b := tx.Bucket(bucket)
			if revision == "" {
				return b.Delete([]byte(name))
			}
			return b.Put([]byte(name), []byte(revision))
		})
		if err != nil {
			return result, err
		}
	}
	return result, errors.Join(failures...)
}

func (c *Client) reconcile(ctx context.Context, files *store.Store, m Manifest, name string, checkpoint map[string]string, onDisk bool, result *Result) (string, string, error) {
	text, err := files.Read(name)
	var local *string
	localRev := ""
	// On a case-insensitive filesystem a differently spelled path can read
	// a sibling. Only an exact directory entry represents this remote name.
	if err == nil && onDisk {
		local = &text
		localRev = Revision(text)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	remote, base := m.Notes[name], checkpoint[name]
	if localRev == remote {
		return remote, "", nil
	}
	// If a deletion races an edit, keep the edit on both sides.
	if remote == base || (remote == "" && local != nil && localRev != base) {
		if err := c.change(ctx, name, m.Workspace, remote, local); err != nil {
			return "", "", err
		}
		result.Pushed++
		return localRev, "", nil
	}
	var next *string
	if remote != "" {
		body, err := c.download(ctx, name, m.Workspace, remote)
		if err != nil {
			return "", "", err
		}
		next = &body
	}
	var copyName string
	if localRev != base && local != nil && next != nil {
		copyName, err = keepLocalCopy(files, name, text, localRev, m.Notes, checkpoint)
		if err != nil {
			return "", "", err
		}
	}
	if err := files.ApplyNote(name, local, next); err != nil {
		return "", copyName, err
	}
	result.Pulled++
	return remote, copyName, nil
}

// A stable name makes retries after an interruption reuse an identical copy.
func keepLocalCopy(files *store.Store, name, body, revision string, remote, checkpoint map[string]string) (string, error) {
	stem := strings.TrimSuffix(name, path.Ext(name))
	for i := 1; ; i++ {
		suffix := revision[:10]
		if i > 1 {
			suffix += fmt.Sprintf("-%d", i)
		}
		candidate := stem + " (local conflict " + suffix + ").md"
		// A previously tracked copy may have a pending remote deletion.
		if rev := remote[candidate]; rev != revision && (rev != "" || checkpoint[candidate] != "") {
			continue
		}
		err := files.Create(candidate, body)
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		existing, err := files.Read(candidate)
		if err == nil && existing == body {
			return candidate, nil
		}
		if err != nil && !errors.Is(err, store.ErrNote) {
			return "", err
		}
	}
}
