package store

func (d *Draft) PendingEdit() (previous, text string, dirty bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.saved, d.pending, d.state.Dirty
}
