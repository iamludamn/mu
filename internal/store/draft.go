package store

import (
	"errors"
	"io/fs"
	"strings"
	"sync"
	"time"
)

const SaveDelay = 500 * time.Millisecond

type SaveState struct {
	Dirty    bool
	Modified time.Time
	Err      error
}

// A Draft is bound to a single file. Flush and the timer serialize writes.
type Draft struct {
	mu       sync.Mutex
	store    *Store
	path     string
	saved    string
	pending  string
	version  uint64
	timer    *time.Timer
	state    SaveState
	wake     func()
	record   func(path, before, after, summary string) error
	recorded string
	summary  string
}

func (s *Store) Draft(name, text string, wake func()) *Draft {
	return &Draft{store: s, path: name, saved: text, pending: text, recorded: text, wake: wake}
}

// RecordSaves observes settled draft edits at the autosave and Flush boundaries.
func (d *Draft) RecordSaves(record func(path, before, after, summary string) error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.recorded, d.record = d.saved, record
}

// Edit reports when undo has removed the last local change after a save failure.
func (d *Draft) Edit(text string) (reload bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if text == d.pending {
		return false
	}
	d.stopTimer()
	d.pending = text
	if text == d.saved && d.state.Err != nil {
		return true
	}
	d.state.Dirty = text != d.saved
	if !d.state.Dirty {
		return false
	}
	version := d.version
	d.timer = time.AfterFunc(SaveDelay, func() {
		d.mu.Lock()
		if d.version != version {
			d.mu.Unlock()
			return
		}
		d.timer = nil
		d.save()
		d.mu.Unlock()
		if d.wake != nil {
			d.wake()
		}
	})
	return false
}

func (d *Draft) State() SaveState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

func (d *Draft) Flush() error {
	return d.FlushWithSummary("")
}

// FlushPath settles this draft only if it still belongs to the incoming path.
func (d *Draft) FlushPath(path string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if path != d.path {
		return nil
	}
	d.stopTimer()
	d.save()
	return d.state.Err
}

// FlushWithSummary records a named boundary for an undo or restore operation.
func (d *Draft) FlushWithSummary(summary string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopTimer()
	if summary != "" {
		d.summary = summary
	}
	d.save()
	return d.state.Err
}

// ReplaceWithSummary saves a reviewed snapshot as one named draft boundary.
func (d *Draft) ReplaceWithSummary(text, summary string) (saved bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopTimer()
	d.save()
	if d.state.Err != nil {
		return false, d.state.Err
	}
	d.pending, d.summary = text, summary
	d.state.Dirty = text != d.saved
	d.save()
	if d.state.Dirty {
		// The visible draft still holds the old text. Keep the failed
		// replacement out of ordinary autosaves.
		err := d.state.Err
		d.pending, d.summary, d.state.Dirty, d.state.Err = d.saved, "", false, nil
		return false, err
	}
	return true, d.state.Err
}

// Reload discards pending edits only when the disk version (or its removal) is known.
func (d *Draft) Reload() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	text, err := d.store.Read(d.path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		d.stopTimer()
		d.saved, d.pending, d.recorded, d.state = text, text, text, SaveState{}
		d.summary = ""
	}
	return text, err
}

// Delete removes the note or an enclosing folder while holding off its autosave.
func (d *Draft) Delete(target string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if target != d.path && !strings.HasPrefix(d.path, target+"/") {
		return ErrPath
	}
	if err := d.store.Delete(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	d.stopTimer()
	d.saved, d.pending, d.recorded, d.state = "", "", "", SaveState{}
	d.summary = ""
	return nil
}

// SaveAs moves the editing session to a new file only after the copy is on disk.
func (d *Draft) SaveAs(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.store.Create(name, d.pending); err != nil {
		return err
	}
	d.stopTimer()
	d.path, d.saved, d.recorded, d.state = name, d.pending, d.pending, SaveState{}
	d.summary = ""
	return nil
}

func (d *Draft) stopTimer() {
	d.version++
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

func (d *Draft) save() {
	if d.state.Dirty {
		stamp, err := d.store.Save(d.path, d.saved, d.pending)
		d.state.Err = err
		if err != nil {
			return
		}
		d.saved = d.pending
		d.state.Dirty = false
		d.state.Modified = stamp
	}
	if d.record != nil && d.recorded != d.saved {
		d.state.Err = d.record(d.path, d.recorded, d.saved, d.summary)
		if d.state.Err != nil {
			return
		}
		d.recorded = d.saved
	}
	d.summary = ""
}
