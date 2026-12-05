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
	if got := app.page.state.Buffer.String(); got != note[:at]+"a 您 "+note[at:] {
		t.Fatal("expected composition to commit at the caret")
	}
}

func TestCompositionKeepsScrolledParagraphInPlace(t *testing.T) {
	note := strings.Repeat("## 河岸\n\n> 雾刚散开。\n\n- "+strings.Repeat("沿河散步的记录和水声。", 7)+"\n", 16)
	note += "- 正在写\n" + strings.Repeat("### 下一段\n", 3)
	app := writingApp(t, note)
	var checkFrame func()
	tt := ui.NewTester(func(c *ui.Context) {
		if checkFrame != nil {
			checkFrame()
		}
		app.View(c)
	}, 920, 740)
	p := app.page
	at := strings.Index(note, "正在写") + len("正在写")
	p.state.Select(at, at)
	tt.Frame()
	line := p.state.Buffer.Pos(at).Line
	y := func() float64 { return p.state.LineTop(line) - p.state.ScrollY() }
	want := y()
	if p.state.ScrollY() <= 0 || want < 0 || want > p.state.ViewportHeight() {
		t.Fatalf("fixture: scroll %g, caret line y %g", p.state.ScrollY(), want)
	}
	// Sample the quote edges above the caret on every frame, including frames
	// immediately followed by another layout in the same input event.
	body, _ := tt.Find("Note body")
	stripe := func() string {
		im := tt.Image()
		var pixels strings.Builder
		for y := int(body.Y); y < int(body.Y+body.H/2); y++ {
			pixels.WriteByte(im.RGBAAt(int(body.X+body.W)-7, y).R)
		}
		return pixels.String()
	}
	before := stripe()
	checkFrame = func() {
		if stripe() != before {
			t.Fatal("content above the caret moved during composition")
		}
	}
	check := func(step string) {
		t.Helper()
		tt.Frame()
		if delta := y() - want; delta < -1 || delta > 1 {
			t.Errorf("%s: paragraph moved %.1f points", step, delta)
		}
	}
	tt.Compose("s", 1)
	check("first key")
	tt.Compose("shi", 3)
	check("update")
	tt.Type("是")
	check("commit")
	tt.Compose("n", 1)
	check("next composition")
	p.inputMethod.cancel()
	check("cancel")
	checkFrame = nil
	multiline := strings.Repeat("另起一行\n", 12) + "好"
	tt.Compose(multiline, ui.UTF16Len(multiline))
	caret, ok := p.state.Rect(p.state.Cursor())
	if !ok || caret.Y < 0 || float64(caret.Y+caret.H) > p.state.ViewportHeight()+1 {
		t.Fatalf("new composition lines did not scroll into view: %+v", caret)
	}
}
