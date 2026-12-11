package store

import (
	"maps"
	"time"
)

// CatalogStamp is the metadata Scan uses to recognize an unchanged entry.
type CatalogStamp struct {
	Modified time.Time
	Size     int64
	Dir      bool
}

func (e Entry) stamp() CatalogStamp {
	return CatalogStamp{Modified: e.Modified, Size: e.size, Dir: e.Dir}
}

// IndexedEntry carries the private search index along with its display data.
// An unchanged note never sends its body or its index across the bridge.
type IndexedEntry struct {
	Entry
	IndexedTitle string
	SearchText   string
	Size         int64
}

func Indexed(e Entry) IndexedEntry {
	return IndexedEntry{Entry: e, IndexedTitle: e.title, SearchText: e.text, Size: e.size}
}

func (w IndexedEntry) unpack() Entry {
	e := w.Entry
	e.title, e.text, e.size = w.IndexedTitle, w.SearchText, w.Size
	return e
}

type CatalogDelta struct {
	Changed []IndexedEntry
	Removed []string
}

func (d CatalogDelta) apply(previous Catalog) Catalog {
	next := maps.Clone(previous)
	if next == nil {
		next = make(Catalog)
	}
	for _, path := range d.Removed {
		delete(next, path)
	}
	for _, w := range d.Changed {
		next[w.Path] = w.unpack()
	}
	return next
}

// FileRequest is the wire format used for local workspace actions.
type FileRequest struct {
	Path     string                  `json:"path,omitempty"`
	To       string                  `json:"to,omitempty"`
	Text     string                  `json:"text,omitempty"`
	Previous string                  `json:"previous,omitempty"`
	Known    map[string]CatalogStamp `json:"known,omitempty"`
	Images   []PastedImage           `json:"images,omitempty"`
}
