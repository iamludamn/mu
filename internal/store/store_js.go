package store

import (
	"time"

	"github.com/iamludamn/mu/internal/webrpc"
)

// Store is a handle to the workspace opened by the native host. Keystrokes
// and the search index stay local; only file operations cross the bridge.
type Store struct{ dir string }

func NewWebStore(dir string) *Store { return &Store{dir: dir} }
func (s *Store) Dir() string        { return s.dir }

func (s *Store) Scan(previous Catalog) (Catalog, error) {
	known := make(map[string]CatalogStamp, len(previous))
	for path, e := range previous {
		known[path] = e.stamp()
	}
	var d CatalogDelta
	if err := webrpc.Call("store.scan", FileRequest{Known: known}, &d); err != nil {
		return nil, err
	}
	return d.apply(previous), nil
}

func (s *Store) Read(path string) (string, error) {
	var out string
	err := webrpc.Call("store.read", FileRequest{Path: path}, &out)
	return out, err
}

func (s *Store) ReadImage(path string) ([]byte, error) {
	var out []byte
	err := webrpc.Call("store.image", FileRequest{Path: path}, &out)
	return out, err
}

func (s *Store) SavePastedImages(path string, images []PastedImage) ([]string, error) {
	var out []string
	err := webrpc.Call("store.paste", FileRequest{Path: path, Images: images}, &out)
	return out, err
}

func (s *Store) NotePath(path string) (string, error) {
	var out string
	err := webrpc.Call("store.notePath", FileRequest{Path: path}, &out)
	return out, err
}

func (s *Store) Save(path, previous, text string) (time.Time, error) {
	var stamp time.Time
	err := webrpc.Call("store.save", FileRequest{Path: path, Previous: previous, Text: text}, &stamp)
	return stamp, err
}

func (s *Store) Create(path, text string) error {
	return webrpc.Call("store.create", FileRequest{Path: path, Text: text}, nil)
}

func (s *Store) CreateUntitled(dir string) (Entry, error) {
	var out IndexedEntry
	err := webrpc.Call("store.untitled", FileRequest{Path: dir}, &out)
	return out.unpack(), err
}

func (s *Store) Mkdir(path string) error {
	return webrpc.Call("store.mkdir", FileRequest{Path: path}, nil)
}

func (s *Store) RenameUntitled(path, title string) (string, error) {
	var out string
	err := webrpc.Call("store.nameUntitled", FileRequest{Path: path, Text: title}, &out)
	return out, err
}

func (s *Store) Rename(from, to string) error {
	return webrpc.Call("store.rename", FileRequest{Path: from, To: to}, nil)
}

func (s *Store) Delete(path string) error {
	return webrpc.Call("store.delete", FileRequest{Path: path}, nil)
}

func (s *Store) NoteStamps() (map[string]NoteStamp, error) {
	var stamps map[string]NoteStamp
	err := webrpc.Call("store.stamps", FileRequest{}, &stamps)
	return stamps, err
}
