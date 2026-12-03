package ui

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

func TestQuoteStaysInPlaceDuringComposition(t *testing.T) {
	// The wrapped paragraph makes the quote's position noticeably different
	// from the estimate the editor has before it measures a new IME buffer.
	note := "# 笔记\n\n" + strings.Repeat("沿河散步的记录和水声。", 10) + "\n\n>" + strings.Repeat("木桥旁有水声", 7)
	app := writingApp(t, note)
	app.setAppearance(theme.Classic, false)
	var tt *ui.Tester
	var body ui.Rect
	var want image.Rectangle
	quoteBounds := func() image.Rectangle {
		im := tt.Image()
		x := int(body.X+body.W) - 7
		canvas := im.RGBAAt(x+10, int(body.Y)+5)
		var tint image.Rectangle
		for y := int(body.Y); y < int(body.Y+body.H); y++ {
			if im.RGBAAt(x, y) != canvas {
				tint = tint.Union(image.Rect(x, y, x+1, y+1))
			}
		}
		return tint
	}
	check := func() {
		if !want.Empty() {
			if got := quoteBounds(); got != want {
				t.Fatalf("quote moved during composition: got %v, want %v", got, want)
			}
		}
	}
	tt = ui.NewTester(func(c *ui.Context) {
		// Inspect the previous rendered frame even when the editor immediately
		// requests another. Checking only the settled image misses the flash.
		check()
		app.View(c)
	}, 720, 900)
	body, _ = tt.Find("Note body")
	at := strings.Index(note, ">") + 1
	app.page.state.Select(at, at)
	tt.Frame()
	want = quoteBounds()
	if want.Empty() {
		t.Fatal("missing quote tint")
	}
	tt.Type("a")
	tt.Compose("ni", 2)
	tt.Compose("nin", 3)
	tt.Type("您")
	check()
	if got := app.page.state.Buffer.String(); got != note[:at]+"a您"+note[at:] {
		t.Fatal("expected composition to commit at the caret")
	}
}
