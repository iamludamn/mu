package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

// CaseMove describes one existing note in an atomic case-only rename.
type CaseMove struct {
	To       string `json:"to"`
	Revision string `json:"revision"`
}

// fold uses the same Unicode equivalence classes as strings.EqualFold.
func fold(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - ('a' - 'A')
		}
		if r < unicode.MaxASCII {
			return r
		}
		key := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			key = min(key, next)
		}
		return key
	}, name)
}

type spelling struct {
	name string // actual component, without its parent
	dir  bool
}

type spellings map[string]spelling // case-folded full path -> entry

// A duplicate in any one snapshot must retain exact names on a filesystem
// that supports them. On other volumes skip only the affected subtree.
type caseIssues map[string]error

func (issues caseIssues) at(name string) bool {
	if len(issues) == 0 {
		return false
	}
	for key := fold(name); key != "."; key = path.Dir(key) {
		if _, ok := issues[key]; ok {
			return true
		}
	}
	return false
}

func (s spellings) add(name string, dir bool, duplicates map[string]string) {
	for name != "." {
		key := fold(name)
		entry := spelling{path.Base(name), dir}
		if prev, ok := s[key]; ok && prev != entry {
			duplicates[key] = name
		}
		s[key] = entry
		name, dir = path.Dir(name), true
	}
}

func noteSpellings(names iter.Seq[string], duplicates map[string]string) spellings {
	index := spellings{}
	for name := range names {
		index.add(name, false, duplicates)
	}
	return index
}

// ValidateCaseMoves checks all affected path components against the final
// notebook, leaving independent case-sensitive notes available as before.
func ValidateCaseMoves(names iter.Seq[string], moves map[string]CaseMove) error {
	duplicates := map[string]string{}
	noteSpellings(names, duplicates)
	for from, move := range moves {
		for to := move.To; from != "."; from, to = path.Dir(from), path.Dir(to) {
			if path.Base(from) != path.Base(to) && duplicates[fold(to)] != "" {
				return fmt.Errorf("ambiguous destination %q", to)
			}
		}
	}
	return nil
}

func (s spellings) canonical(name string, exact caseIssues) string {
	parts := strings.Split(name, "/")
	var prefix string
	for i, part := range parts {
		prefix = path.Join(prefix, fold(part))
		if _, ok := exact[prefix]; ok {
			break
		}
		if entry, ok := s[prefix]; ok {
			parts[i] = entry.name
		}
	}
	return strings.Join(parts, "/")
}

func chooseSpellings(local, remote, base spellings, emptyDirs map[string]bool, exact, blocked caseIssues) spellings {
	target := maps.Clone(remote)
	for key, l := range local {
		if exact.at(key) {
			continue
		}
		r, ok := remote[key]
		switch {
		case !ok || l == r:
			target[key] = l
		case l.dir != r.dir:
			blocked[key] = fmt.Errorf("file and folder conflict at %q", key)
		case emptyDirs[key] || base[key] == l:
			target[key] = r
		case base[key] == r:
			target[key] = l
		default:
			blocked[key] = fmt.Errorf("both sides use different spellings %q and %q at %q; choose one spelling", l.name, r.name, path.Dir(key))
		}
	}
	return target
}

// Align paths before comparing content. An ordinary delete followed by a
// download cannot express a case-only rename on a case-insensitive volume.
func (c *Client) alignCase(ctx context.Context, files *store.Store, m Manifest, base map[string]string, state syncCheckpoint, result *Result, blocked caseIssues, timelines *collab.Store) ([]string, error) {
	notes, dirs, err := files.SyncPaths()
	if err != nil {
		return nil, err
	}
	duplicates := map[string]string{}
	remote := noteSpellings(maps.Keys(m.Notes), duplicates)
	checkpoint := noteSpellings(maps.Keys(base), duplicates)
	localDuplicates := map[string]string{}
	local := noteSpellings(slices.Values(notes), localDuplicates)
	emptyDirs := map[string]bool{}
	for _, dir := range dirs {
		// Empty directories are not synced, but their actual spelling
		// matters when downloading a note into an existing directory.
		key := fold(dir)
		if _, ok := remote[key]; ok {
			if _, tracked := local[key]; !tracked {
				emptyDirs[key] = true
			}
			local.add(dir, true, localDuplicates)
		}
	}
	maps.Copy(duplicates, localDuplicates)
	exact := caseIssues{}
	for key, name := range duplicates {
		exact[key] = nil
		if _, represented := localDuplicates[key]; represented {
			continue
		}
		sensitive, err := files.CaseSensitiveAt(path.Dir(name))
		if err != nil {
			blocked[key] = err
		} else if !sensitive {
			blocked[key] = fmt.Errorf("this filesystem cannot represent the different spellings of %q", name)
		}
	}
	target := chooseSpellings(local, remote, checkpoint, emptyDirs, exact, blocked)
	maps.Copy(exact, blocked)
	moves := map[string]CaseMove{}
	for from, rev := range m.Notes {
		if to := target.canonical(from, exact); to != from {
			moves[from] = CaseMove{to, rev}
		}
	}
	if len(moves) > 0 {
		if err := c.renameNotes(ctx, m, moves); err != nil {
			// A stale snapshot, or a server without the atomic endpoint, can
			// defer this rename while independent notes still synchronize.
			for from, move := range moves {
				for to := move.To; from != "."; from, to = path.Dir(from), path.Dir(to) {
					if path.Base(from) != path.Base(to) {
						key := fold(to)
						blocked[key] = fmt.Errorf("case rename %s: %w", to, err)
						exact[key] = blocked[key]
					}
				}
			}
		} else {
			result.Pushed += len(moves)
		}
	}
	// Parents precede children in the sorted folded paths. Move an entire
	// directory with its attachments, including notes edited while offline.
	for _, key := range slices.Sorted(maps.Keys(local)) {
		if exact.at(key) {
			continue
		}
		old := local[key].name
		if next := target[key].name; next != old {
			parent := target.canonical(path.Dir(key), exact)
			if err := files.Rename(path.Join(parent, old), path.Join(parent, next)); err != nil {
				blocked[key] = err
				exact[key] = err
			}
		}
	}
	present := map[string]bool{}
	for i, name := range notes {
		to := target.canonical(name, exact)
		if name != to {
			result.Pulled++
			if timelines != nil {
				if err := timelines.Rename(name, to); err != nil {
					return nil, err
				}
			}
		}
		notes[i] = to
		present[to] = true
	}

	// A crash between a physical rename and this transaction is recoverable:
	// the already-matching names still project the legacy checkpoint forward.
	changes := map[string]string{}
	for from := range base {
		if to := target.canonical(from, exact); to != from {
			changes[from] = to
		}
	}
	if timelines != nil {
		for _, from := range slices.Sorted(maps.Keys(changes)) {
			if err := timelines.Rename(from, changes[from]); err != nil {
				return nil, err
			}
		}
	}
	if len(changes) == 0 {
		return notes, nil
	}
	err = state.movePaths(changes, base, present, m.Notes)
	return notes, err
}

func (c *Client) renameNotes(ctx context.Context, m Manifest, moves map[string]CaseMove) error {
	data, err := json.Marshal(moves)
	if err != nil {
		return err
	}
	resp, err := c.request(ctx, "POST", "/v1/rename", m.Workspace, "", bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("atomic rename requires support for /v1/rename: %w", err)
	}
	if err := resp.Body.Close(); err != nil {
		return err
	}
	for from, move := range moves {
		delete(m.Notes, from)
		m.Notes[move.To] = move.Revision
		if revision := m.EventRevisions[from]; revision != "" {
			delete(m.EventRevisions, from)
			m.EventRevisions[move.To] = revision
		}
	}
	return nil
}

func (s syncCheckpoint) movePaths(changes, base map[string]string, present map[string]bool, remote map[string]string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		state, ancestors := tx.Bucket(s.bucket), tx.Bucket(ancestorBucket(s.bucket))
		for from, to := range changes {
			rev := base[from]
			delete(base, from)
			if err := state.Delete([]byte(from)); err != nil {
				return err
			}
			// If a rename raced a deletion, keep the surviving note.
			if present[to] && remote[to] != "" {
				base[to] = rev
				if err := state.Put([]byte(to), []byte(rev)); err != nil {
					return err
				}
				if ancestors != nil {
					if body := ancestors.Get([]byte(from)); body != nil {
						if err := ancestors.Put([]byte(to), slices.Clone(body)); err != nil {
							return err
						}
					}
				}
			}
			if ancestors != nil {
				if err := ancestors.Delete([]byte(from)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
