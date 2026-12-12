package store

import "reflect"

type Session struct {
	Pinned           []string `json:"pinned,omitempty"`
	CloudURL         string   `json:"cloudURL,omitempty"`
	CloudPreviousURL string   `json:"cloudPreviousURL,omitempty"`
	CloudWorkspace   string   `json:"cloudWorkspace,omitempty"`
	Current          string   `json:"current"`
	Order            Order    `json:"order"`
	SidebarOpen      bool     `json:"sidebarOpen,omitempty"`
	KeySound         string   `json:"keySound,omitempty"`
	Home             bool     `json:"home,omitempty"`
	ZoomStep         int      `json:"zoomStep,omitempty"`
}

func (s Session) Equal(other Session) bool { return reflect.DeepEqual(s, other) }

type PastedImage struct {
	Data   []byte
	Format string
}

// NoteStamp is enough to detect a change without reading the note.
type NoteStamp struct {
	ModifiedNanos int64
	Size          int64
}
