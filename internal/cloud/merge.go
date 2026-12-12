package cloud

import (
	"bytes"
	"strings"

	"github.com/epiclabs-io/diff3"
	bolt "go.etcd.io/bbolt"
)

// Limit diff work on mobile. Larger notes still sync with lossless conflict copies.
func canMerge(body string) bool {
	return len(body) <= 512<<10 && strings.Count(body, "\n") < 2048
}

// Give diff3 stable positions. Repeated Markdown lines (including blanks)
// must not be matched to a different occurrence in another draft.
type mergeBlock struct {
	slot int
	text string
}

func replacements(base, edited []string) bool {
	if len(base) != len(edited) {
		return false
	}
	removed := map[string]bool{}
	for i, line := range base {
		if line != edited[i] {
			removed[line] = true
		}
	}
	for i, line := range edited {
		if line != base[i] && removed[line] {
			return false // a line may have moved
		}
	}
	return true
}

// A line occurring once in each draft can delimit variable-length edits.
// Order changes make those anchors ambiguous, so defer to a conflict copy.
func uniqueLines(lines []string) map[string]int {
	index := make(map[string]int, len(lines))
	for i, line := range lines {
		if _, exists := index[line]; exists {
			index[line] = -1
		} else {
			index[line] = i
		}
	}
	return index
}

func mergeMarkdown(base, local, remote string) (string, bool) {
	if !canMerge(base) || !canMerge(local) || !canMerge(remote) {
		return "", false
	}
	// SplitAfter retains CRLF and a missing final newline.
	drafts := [3][]string{strings.SplitAfter(base, "\n"), strings.SplitAfter(local, "\n"), strings.SplitAfter(remote, "\n")}
	var blocks [3][]mergeBlock
	appendBlock := func(side int, text string) {
		blocks[side] = append(blocks[side], mergeBlock{len(blocks[side]), text})
	}
	if replacements(drafts[0], drafts[1]) && replacements(drafts[0], drafts[2]) {
		for side, lines := range drafts {
			for _, line := range lines {
				appendBlock(side, line)
				appendBlock(side, "") // stable boundary even between adjacent edited lines
			}
		}
	} else {
		var indexes [3]map[string]int
		for side, lines := range drafts {
			indexes[side] = uniqueLines(lines)
		}
		var start [3]int
		for i, line := range drafts[0] {
			left, l := indexes[1][line]
			right, r := indexes[2][line]
			if indexes[0][line] < 0 || !l || left < 0 || !r || right < 0 {
				continue
			}
			if left < start[1] || right < start[2] {
				return "", false
			}
			for side, at := range [3]int{i, left, right} {
				appendBlock(side, strings.Join(drafts[side][start[side]:at], ""))
				appendBlock(side, line)
				start[side] = at + 1
			}
		}
		for side, lines := range drafts {
			appendBlock(side, strings.Join(lines[start[side]:], ""))
		}
	}
	var merged strings.Builder
	for _, block := range diff3.Diff3Merge(blocks[1], blocks[0], blocks[2], true) {
		if block.Conflict != nil {
			return "", false
		}
		for _, part := range block.Ok {
			merged.WriteString(part.text)
		}
	}
	return merged.String(), true
}

func ancestorBucket(bucket []byte) []byte { return []byte("\x00ancestor\x00" + string(bucket)) }

type syncCheckpoint struct {
	db     *bolt.DB
	bucket []byte
}

func (s syncCheckpoint) merge(name, revision, local, remote string) (string, bool, error) {
	if revision == "" || !canMerge(local) || !canMerge(remote) {
		return "", false, nil
	}
	var base *string
	err := s.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(ancestorBucket(s.bucket)); b != nil {
			if data := b.Get([]byte(name)); data != nil {
				body := string(data)
				base = &body
			}
		}
		return nil
	})
	// Check the hash too: a v0.12.0 client may have advanced only the revision.
	if err != nil || base == nil || Revision(*base) != revision {
		return "", false, err
	}
	merged, ok := mergeMarkdown(*base, local, remote)
	return merged, ok, nil
}

// Save the revision and its common text atomically. The old revision-only
// bucket stays readable by v0.12.0. A clean sync seeds missing ancestors.
func (s syncCheckpoint) save(name, previous string, body *string) error {
	key := []byte(name)
	revision := ""
	var snapshot []byte
	if body != nil {
		revision = Revision(*body)
		if canMerge(*body) {
			snapshot = []byte(*body)
		}
	}
	if revision == previous {
		current := false
		err := s.db.View(func(tx *bolt.Tx) error {
			var old []byte
			if b := tx.Bucket(ancestorBucket(s.bucket)); b != nil {
				old = b.Get(key)
			}
			current = (old == nil) == (snapshot == nil) && bytes.Equal(old, snapshot)
			return nil
		})
		if err != nil || current {
			return err
		}
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if pending := tx.Bucket(pendingBucket(s.bucket)); pending != nil {
			if err := pending.Delete(key); err != nil {
				return err
			}
		}
		ancestors, err := tx.CreateBucketIfNotExists(ancestorBucket(s.bucket))
		if err != nil {
			return err
		}
		if snapshot == nil {
			err = ancestors.Delete(key)
		} else {
			err = ancestors.Put(key, snapshot)
		}
		if err != nil {
			return err
		}
		revisions := tx.Bucket(s.bucket)
		if revision == "" {
			return revisions.Delete(key)
		}
		return revisions.Put(key, []byte(revision))
	})
}
