package cloud

import (
	"bytes"
	"errors"
	"fmt"

	bolt "go.etcd.io/bbolt"
)

// Migration is supplied out of band by the owner after copying a notebook.
type Migration struct {
	From      string `json:"from"`
	Workspace string `json:"workspace"`
}

var retiredCheckpoints = []byte("\x00retired")

func (c *Client) checkMigration(tx *bolt.Tx, workspace string, target []byte) error {
	retired := tx.Bucket(retiredCheckpoints)
	if retired != nil && retired.Get(target) != nil {
		return errors.New("this notebook moved; use its new server URL")
	}
	m := c.migration
	if m == (Migration{}) {
		return nil
	}
	if workspace != m.Workspace {
		return errors.New("destination workspace ID differs from migration configuration")
	}
	source := []byte(m.From + "\x00" + workspace)
	if retired != nil {
		if dest := retired.Get(source); dest != nil {
			if bytes.Equal(dest, target) {
				return nil // migration already committed
			}
			return errors.New("previous notebook already migrated to another destination")
		}
	}
	if tx.Bucket(target) != nil {
		return errors.New("destination already has a separate sync history")
	}
	if tx.Bucket(source) == nil {
		// A fresh installation can use the owner's pinned workspace ID. A
		// previously synced folder must match that exact notebook on disk.
		// Metadata buckets start with NUL; connection buckets start with an HTTP URL.
		if k, _ := tx.Cursor().Seek([]byte("http")); bytes.HasPrefix(k, []byte("http")) {
			return errors.New("no local checkpoint matches the previous server and workspace")
		}
	}
	for _, keys := range [][2][]byte{
		{source, target},
		{ancestorBucket(source), ancestorBucket(target)},
		{pendingBucket(source), pendingBucket(target)},
	} {
		src := tx.Bucket(keys[0])
		if src == nil {
			continue
		}
		dest, err := tx.CreateBucket(keys[1])
		if err != nil {
			return err
		}
		if err := src.ForEach(dest.Put); err != nil {
			return fmt.Errorf("copy sync checkpoint: %w", err)
		}
	}
	retired, err := tx.CreateBucketIfNotExists(retiredCheckpoints)
	if err != nil {
		return err
	}
	return retired.Put(source, target)
}
