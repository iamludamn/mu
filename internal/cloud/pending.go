package cloud

import (
	"encoding/json"
	"slices"

	bolt "go.etcd.io/bbolt"
)

func pendingBucket(bucket []byte) []byte { return []byte("\x00pending\x00" + string(bucket)) }

// A retry can read the old manifest just before an earlier PUT commits.
// Remember each conditional write from this base until the server advances.
// Revisions are SHA-256 hex, with the empty string representing deletion.
type pendingWrites struct {
	Base string
	Sent []string
}

func (s syncCheckpoint) stage(name, base, sent string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(pendingBucket(s.bucket))
		if err != nil {
			return err
		}
		key := []byte(name)
		p := pendingWrites{Base: base}
		if data := b.Get(key); data != nil {
			if err := json.Unmarshal(data, &p); err != nil {
				return err
			}
			if p.Base != base {
				p = pendingWrites{Base: base}
			}
		}
		if slices.Contains(p.Sent, sent) {
			return nil
		}
		p.Sent = append(p.Sent, sent)
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return b.Put(key, data)
	})
}

// Resolve interrupted writes before renames or conflict detection. An exact
// match advances only the checkpoint. The file may have been edited, reverted
// or removed since the request left this device.
func recoverWrites(tx *bolt.Tx, bucket []byte, remote map[string]string) error {
	pending := tx.Bucket(pendingBucket(bucket))
	if pending == nil {
		return nil
	}
	revisions := tx.Bucket(bucket)
	ancestors := tx.Bucket(ancestorBucket(bucket))
	var resolved []string
	err := pending.ForEach(func(path, record []byte) error {
		var p pendingWrites
		if err := json.Unmarshal(record, &p); err != nil {
			return err
		}
		current := remote[string(path)]
		sameBase := p.Base == string(revisions.Get(path))
		if sameBase && current == p.Base {
			return nil // An outstanding write could still win the race.
		}
		resolved = append(resolved, string(path))
		if !sameBase || !slices.Contains(p.Sent, current) {
			return nil // Unrecognized remote changes need normal reconciliation.
		}
		// The previous merge text belongs to the old revision. A clean
		// sync will seed it again from the corresponding local text.
		if ancestors != nil {
			if err := ancestors.Delete(path); err != nil {
				return err
			}
		}
		if current == "" {
			return revisions.Delete(path)
		}
		return revisions.Put(path, []byte(current))
	})
	if err != nil {
		return err
	}
	for _, name := range resolved {
		if err := pending.Delete([]byte(name)); err != nil {
			return err
		}
	}
	return nil
}
