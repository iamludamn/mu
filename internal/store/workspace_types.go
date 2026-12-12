package store

type Session struct {
	CloudURL         string `json:"cloudURL,omitempty"`
	CloudPreviousURL string `json:"cloudPreviousURL,omitempty"`
	CloudWorkspace   string `json:"cloudWorkspace,omitempty"`
	Current          string `json:"current"`
	Order            Order  `json:"order"`
	SidebarOpen      bool   `json:"sidebarOpen,omitempty"`
	Appearance       string `json:"appearance,omitempty"`
	KeySound         string `json:"keySound,omitempty"`
	Home             bool   `json:"home,omitempty"`
	List             bool   `json:"list,omitempty"`
	ZoomStep         int    `json:"zoomStep,omitempty"`
}

type PastedImage struct {
	Data   []byte
	Format string
}

// NoteStamp is enough to detect a change without reading the note.
type NoteStamp struct {
	ModifiedNanos int64
	Size          int64
}
