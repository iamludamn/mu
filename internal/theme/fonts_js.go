package theme

import (
	"errors"
	"sync"
	"syscall/js"
)

// Browsers cache the font files independently from the application. Wait for
// the faces before measuring the first note, so cached layout never reflects
// a temporary fallback. This runs at startup, before the UI event loop.
var PrepareFonts = sync.OnceValue(func() error {
	faces := []struct{ file, family, weight, style string }{
		{"Inter-Regular.otf", proseLatin, "400", "normal"},
		{"Inter-Italic.otf", proseLatin, "400", "italic"},
		{"Inter-SemiBold.otf", proseLatin, "600", "normal"},
		{"Inter-SemiBoldItalic.otf", proseLatin, "600", "italic"},
		{"SourceHanSansCN-Regular.otf", proseHan, "400", "normal"},
		{"SourceHanSansCN-Medium.otf", proseHan, "500", "normal"},
	}
	doc := js.Global().Get("document")
	fonts := doc.Get("fonts")
	loading := make([]any, 0, len(faces))
	for _, f := range faces {
		face := js.Global().Get("FontFace").New(f.family, "url(fonts/"+f.file+")", map[string]any{"weight": f.weight, "style": f.style})
		fonts.Call("add", face)
		loading = append(loading, face.Call("load"))
	}
	done := make(chan error, 1)
	loaded := js.FuncOf(func(js.Value, []js.Value) any { done <- nil; return nil })
	failed := js.FuncOf(func(js.Value, []js.Value) any {
		done <- errors.New("could not load Mu's bundled browser fonts")
		return nil
	})
	defer loaded.Release()
	defer failed.Release()
	js.Global().Get("Promise").Call("all", loading).Call("then", loaded, failed)
	return <-done
})
