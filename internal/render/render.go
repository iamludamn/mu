// Package render runs Mu's static export code in a disposable Chromium process.
package render

type Input struct {
	HTML         string `json:"html,omitempty"`
	Markdown     string `json:"markdown,omitempty"`
	Block        int    `json:"block"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	DocumentMode bool   `json:"documentMode"`
}

type Image struct {
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	ContentWidth  int    `json:"contentWidth"`
	ContentHeight int    `json:"contentHeight"`
	PixelsWide    int    `json:"pixelsWide"`
	PixelsHigh    int    `json:"pixelsHigh"`
	OverflowX     bool   `json:"overflowX"`
	OverflowY     bool   `json:"overflowY"`
	Path          string `json:"path,omitempty"`
	Data          []byte `json:"data,omitempty"`
}

type Output struct {
	Images   []Image `json:"images"`
	Markdown string  `json:"markdown,omitempty"`
	Error    string  `json:"error,omitempty"`
}
