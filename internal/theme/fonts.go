package theme

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/Newsreader16pt-*.ttf fonts/SourceHanSerifCN-*.otf fonts/*-OFL.txt
var fontFiles embed.FS

var PrepareFonts = sync.OnceValue(func() error {
	faces := []struct{ family, file string }{
		{"Newsreader", "Newsreader16pt-Regular.ttf"},
		{"Newsreader", "Newsreader16pt-Italic.ttf"},
		{"Newsreader", "Newsreader16pt-Bold.ttf"},
		{"Newsreader", "Newsreader16pt-BoldItalic.ttf"},
		{"Source Han Serif CN", "SourceHanSerifCN-Regular.otf"},
		{"Source Han Serif CN", "SourceHanSerifCN-Bold.otf"},
	}
	for _, face := range faces {
		data, err := fontFiles.ReadFile("fonts/" + face.file)
		if err != nil {
			return err
		}
		if err := ui.RegisterFont(data, face.family); err != nil {
			return err
		}
	}
	return nil
})
