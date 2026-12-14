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

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

type Result struct {
	Pushed, Pulled int
	Copies         []string
	EventsChanged  bool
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
	return c.SyncWithOptions(ctx, files, stateFile, SyncOptions{})
}

type SyncOptions struct {
	Collaboration  *collab.Store
	BeforePull     func(path string) error
	IsDirty        func(path string) bool
	CoalesceWindow time.Duration
	FrozenEventID  func(path string) string
}

func (c *Client) SyncWithOptions(ctx context.Context, files *store.Store, stateFile string, options SyncOptions) (Result, error) {
	var result Result
	timelines := options.Collaboration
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
		if err := c.checkMigration(tx, m.Workspace, bucket); err != nil {
			return err
		}
		b, err := tx.CreateBucketIfNotExists(bucket)
		if err != nil {
			return err
		}
		if err := recoverWrites(tx, bucket, m.Notes); err != nil {
			return err
		}
		return b.ForEach(func(k, v []byte) error { base[string(k)] = string(v); return nil })
	})
	if err != nil {
		return result, err
	}
	state := syncCheckpoint{db, bucket}
	if timelines != nil && m.EventRevisions != nil {
		if err := c.syncRenames(ctx, files, m, base, state, timelines, &result); err != nil {
			return result, err
		}
	}
	blocked := caseIssues{}
	local, err := c.alignCase(ctx, files, m, base, state, &result, blocked, timelines)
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
	for _, key := range slices.Sorted(maps.Keys(blocked)) {
		failures = append(failures, blocked[key])
	}
	for i := 0; i < len(queue); i++ {
		if err := ctx.Err(); err != nil {
			return result, errors.Join(append(failures, err)...)
		}
		name := queue[i]
		if blocked.at(name) {
			continue
		}
		if options.BeforePull != nil && onDisk[name] && m.Notes[name] != base[name] {
			if err := options.BeforePull(name); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", name, err))
				continue
			}
		}
		if timelines != nil && onDisk[name] && (options.IsDirty == nil || !options.IsDirty(name)) {
			if text, readErr := files.Read(name); readErr == nil {
				localRev := Revision(text)
				if m.Notes[name] != "" && m.Notes[name] == localRev && m.Notes[name] != base[name] {
					if err := timelines.SetBaseline(name, text); err != nil {
						failures = append(failures, fmt.Errorf("%s baseline: %w", name, err))
						continue
					}
				} else {
					window := options.CoalesceWindow
					if window == 0 {
						window = collab.DefaultCoalesceWindow
					}
					frozen := ""
					if options.FrozenEventID != nil {
						frozen = options.FrozenEventID(name)
					}
					if _, recorded, err := timelines.RecordExternalUpdate(name, text, window, frozen); err != nil {
						failures = append(failures, fmt.Errorf("%s baseline: %w", name, err))
						continue
					} else if recorded {
						result.EventsChanged = true
					}
				}
			}
		}
		pulledBefore := result.Pulled
		body, copyName, err := c.reconcile(ctx, files, m, name, base, onDisk[name], state, &result, options.IsDirty)
		if copyName != "" {
			if timelines != nil {
				if copyText, readErr := files.Read(copyName); readErr == nil {
					_ = timelines.SetBaseline(copyName, copyText)
				}
			}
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
		// Content and events have independent revisions. Persist the
		// acknowledged content before the next network round trip.
		if err := state.save(name, base[name], body); err != nil {
			return result, err
		}
		if timelines != nil {
			if body == nil {
				_ = timelines.DeleteBaseline(name)
			} else if result.Pulled > pulledBefore {
				_ = timelines.SetBaseline(name, *body)
			}
		}
		if timelines != nil && m.EventRevisions != nil && body != nil {
			changed, err := c.syncEvents(ctx, m.Workspace, name, m.EventRevisions[name], timelines)
			result.EventsChanged = result.EventsChanged || changed
			if err != nil {
				failures = append(failures, fmt.Errorf("%s events: %w", name, err))
			}
		}
	}
	return result, errors.Join(failures...)
}

func (c *Client) reconcile(ctx context.Context, files *store.Store, m Manifest, name string, checkpoint map[string]string, onDisk bool, state syncCheckpoint, result *Result, isDirty func(string) bool) (*string, string, error) {
	text, err := files.Read(name)
	var local *string
	localRev := ""
	// Case aliases were reconciled before this scan. A new alias or a
	// disappearing entry now means the filesystem changed concurrently.
	if (err == nil && !onDisk) || (onDisk && errors.Is(err, fs.ErrNotExist)) {
		return nil, "", store.ErrConflict
	}
	if err == nil {
		local = &text
		localRev = Revision(text)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	remote, base := m.Notes[name], checkpoint[name]
	if localRev == remote {
		return local, "", nil
	}
	// If a deletion races an edit, keep the edit on both sides.
	if remote == base || (remote == "" && local != nil && localRev != base) {
		// Only journal exact local snapshots. A merge produced below has
		// never been on disk and must not be mistaken for our local base.
		if err := state.stage(name, base, localRev); err != nil {
			return nil, "", err
		}
		if err := c.change(ctx, name, m.Workspace, remote, local); err != nil {
			return nil, "", err
		}
		result.Pushed++
		return local, "", nil
	}
	var next *string
	if remote != "" {
		body, err := c.download(ctx, name, m.Workspace, remote)
		if err != nil {
			return nil, "", err
		}
		next = &body
	}
	// Typing can resume during a download. Do not create a conflict
	// copy or replace the file under an unsaved draft. ApplyNote also
	// checks the original disk contents in case the draft already saved.
	checkPull := func() error {
		if isDirty != nil && isDirty(name) {
			return errors.New("waiting for pending edits")
		}
		return ctx.Err()
	}
	var copyName string
	if localRev != base && local != nil && next != nil {
		merged, clean, err := state.merge(name, base, text, *next)
		if err != nil {
			return nil, "", err
		}
		if err := checkPull(); err != nil {
			return nil, "", err
		}
		if clean {
			if merged != *next {
				if err := c.change(ctx, name, m.Workspace, remote, &merged); err != nil {
					return nil, "", err
				}
				result.Pushed++
			}
			next = &merged
		} else {
			copyName, err = keepLocalCopy(files, name, text, localRev, m.Notes, checkpoint)
			if err != nil {
				return nil, "", err
			}
		}
	}
	if err := checkPull(); err != nil {
		return nil, copyName, err
	}
	if err := files.ApplyNote(name, local, next); err != nil {
		return nil, copyName, err
	}
	result.Pulled++
	return next, copyName, nil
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
		// Conflict copies belong beside the original, including in legacy folders.
		err := files.ApplyNote(candidate, nil, &body)
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, store.ErrConflict) && !errors.Is(err, store.ErrNote) {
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
