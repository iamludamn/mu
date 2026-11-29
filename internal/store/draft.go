package store

import (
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
	mu      sync.Mutex
	store   *Store
	path    string
	saved   string
	pending string
	version uint64
	timer   *time.Timer
	state   SaveState
	wake    func()
}

func (s *Store) Draft(name, text string, wake func()) *Draft {
	return &Draft{store: s, path: name, saved: text, pending: text, wake: wake}
}

func (d *Draft) Edit(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if text == d.pending {
		return
	}
	d.stopTimer()
	d.pending = text
	d.state.Dirty = text != d.saved || d.state.Err != nil
	if !d.state.Dirty {
		return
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
}

func (d *Draft) State() SaveState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

func (d *Draft) Flush() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopTimer()
	d.save()
	return d.state.Err
}

// SaveAs moves the editing session to a new file only after the copy is on disk.
func (d *Draft) SaveAs(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.store.Create(name, d.pending); err != nil {
		return err
	}
	d.stopTimer()
	d.path, d.saved, d.state = name, d.pending, SaveState{}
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
	if !d.state.Dirty {
		return
	}
	stamp, err := d.store.Save(d.path, d.saved, d.pending)
	d.state.Err = err
	if err == nil {
		d.saved = d.pending
		d.state.Dirty = false
		d.state.Modified = stamp
	}
}
