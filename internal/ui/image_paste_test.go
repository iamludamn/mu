package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"path"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func pasteTestPNG(t *testing.T, red uint8) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 2, 3))
	im.SetRGBA(0, 0, color.RGBA{R: red, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, im); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestPasteImageFromClipboard(t *testing.T) {
	const before = "Before replace after"
	data := pasteTestPNG(t, 255)
	a, tt := writingTest(t, before)
	a.page.state.Select(len("Before "), len("Before replace"))
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
	tt.Key(commandKey(), ui.KeyV)
	refs := pastedImageRefs(a)
	if len(refs) != 1 || path.Dir(refs[0]) != "assets" || a.text != "Before \n\n![Image]("+refs[0]+")\n\n after" {
		t.Fatalf("paste produced %q with refs %v", a.text, refs)
	}
	if _, ok := tt.Find("Image"); !ok {
		t.Fatal("pasted image has no preview")
	}
	after := a.text
	tt.Command("undo")
	if a.text != before {
		t.Fatalf("undo produced %q", a.text)
	}
	tt.Command("redo")
	if a.text != after {
		t.Fatalf("redo produced %q", a.text)
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if saved, err := a.files.Read("A.md"); err != nil || saved != after {
		t.Fatalf("saved note = %q, %v", saved, err)
	}
	if saved, err := a.files.ReadImage(refs[0]); err != nil || !bytes.Equal(saved, data) {
		t.Fatalf("saved image differs: %v", err)
	}
}

func TestPasteTextAndStandaloneImageRepresentations(t *testing.T) {
	const caption = "Screenshot caption"
	image := transfer.Bytes(transfer.PNG, pasteTestPNG(t, 42))
	data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(caption)), image))
	a, tt := writingTest(t, "")
	tt.SetClipboardData(data)
	tt.Command("paste")
	refs := pastedImageRefs(a)
	if len(refs) != 1 || a.text != caption+"\n\n![Image]("+refs[0]+")\n" {
		t.Fatalf("paste produced %q with refs %v", a.text, refs)
	}
}

func pastedImageRefs(a *App) []string {
	var refs []string
	for i := 1; i < a.page.markdown.Len(); i++ {
		for _, node := range a.page.markdown.Inlines(i) {
			if node.Kind == parser.Image {
				refs = append(refs, node.Dest)
			}
		}
	}
	return refs
}
