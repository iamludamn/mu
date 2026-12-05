package ui

import (
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMacNoteToolbarAlignsWithWindowControls(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("uses the macOS traffic light geometry")
	}
	app, tt := writingTest(t, "# Field notes")
	tt.SetSize(1600, 700)
	bar := ui.TitleBar{Height: 50, Left: 76, Bottom: 32}
	tt.SetTitleBar(bar)
	center := float64(bar.Height / 2)
	for _, step := range []int{-3, 0, 1, 5} {
		app.AdjustZoom(0)
		app.AdjustZoom(step)
		tt.Frame()
		for range 2 {
			for _, label := range []string{"Back to library", "Copy file path", "Switch notes"} {
				r, ok := tt.Find(label)
				if !ok || math.Abs(float64(r.Y+r.H/2)-center) > 0.5 || math.Abs(float64(r.H-26)) > 0.5 {
					t.Fatalf("%s at zoom step %d, sidebar open=%t: %+v", label, step, app.sidebarOpen, r)
				}
				if label == "Back to library" && r.X < bar.Left+6 {
					t.Fatalf("return button overlaps traffic lights: %+v", r)
				}
			}
			tt.Key(commandKey()|ui.Shift, ui.KeyO)
		}
	}
}

func TestWindowZoomShortcuts(t *testing.T) {
	const original = "# Field notes\r\n\r\nA walk along the river.\r\n"
	app, tt := writingTest(t, original)
	cmd := commandKey()
	selection := app.page.state.Selection()
	checkSize := func(label string, height, factor float32) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok || math.Abs(float64(r.H-height*factor)) > 1 || math.Abs(float64(app.layout.width*factor-920)) > 1 {
			t.Fatalf("%s at %.0f%%: bounds %+v, viewport %.1f", label, factor*100, r, app.layout.width)
		}
	}
	tt.Key(cmd, ui.KeyMinus)
	checkSize("Back to library", 26, 0.9)
	tt.Key(cmd|ui.Shift, ui.KeyEqual)
	checkSize("Back to library", 26, 1)
	tt.Key(cmd, ui.KeyEqual)
	checkSize("Back to library", 26, 1.1)
	if app.page.state.Selection() != selection {
		t.Fatal("zoom moved the insertion point")
	}
	if err := tt.Click("Back to library"); err != nil || !app.home {
		t.Fatalf("zoomed return button: %v", err)
	}
	tt.Key(cmd, ui.Key0)
	checkSize("Mu", 32, 1)
	if err := tt.Click("Search notes"); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		tt.Key(cmd, ui.KeyMinus)
	}
	checkSize("Mu", 32, 0.75)
	restored, err := New(app.files, nil, app.Session())
	if err != nil || restored.zoomStep != app.zoomStep {
		t.Fatalf("zoom lost on reopen: %v", err)
	}
	tt.Key(cmd, ui.KeyK)
	tt.Key(cmd, ui.Key0)
	if !app.dialog.open || app.dialog.input != "" || app.zoomStep != 0 {
		t.Fatal("reset failed in command palette")
	}
	for range 12 {
		tt.Key(cmd, ui.KeyEqual)
	}
	if app.layout.width != 460 {
		t.Fatalf("expected 200%% in the palette, viewport %.1f", app.layout.width)
	}
	if got, err := app.files.Read("A.md"); err != nil || got != original {
		t.Fatalf("zoom edited the note: %q, %v", got, err)
	}
}

func TestZoomedOutTouchTargets(t *testing.T) {
	app, tt := writingTest(t, "# Riverbank\n\n- [ ] Listen\n")
	app.layout.touch = true
	tt.SetSize(744, 1133)
	for range 3 {
		tt.Key(commandKey(), ui.KeyMinus)
	}
	for _, label := range []string{"Switch notes", "Back to library", "Mark complete"} {
		r, ok := tt.Find(label)
		if !ok || r.W < 43.9 || r.H < 43.9 {
			t.Fatalf("%s at 75%%: %+v", label, r)
		}
	}
}

func TestPinchOnNoteBody(t *testing.T) {
	const body = "# Field notes\n\nRain along the river."
	app, tt := writingTest(t, body)
	tt.SetSize(744, 1133)
	r, ok := tt.Find("Note body")
	if !ok {
		t.Fatal("note body is missing")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Pinch(x, y, 1.5)
	if app.zoomStep != 0 {
		t.Fatal("touch gesture changed desktop zoom")
	}
	app.layout.touch = true
	tt.Frame()
	selection := app.page.state.Selection()
	for range 4 {
		tt.Pinch(x, y, 1.025)
	}
	if app.zoomStep != 1 {
		t.Fatalf("incremental pinch zoomed to step %d", app.zoomStep)
	}
	tt.Pinch(x, y, 4)
	if zoomFactors[actualSizeIndex+app.zoomStep] != 2 {
		t.Fatal("pinch did not reach upper bound")
	}
	tt.Pinch(x, y, 0.25)
	if zoomFactors[actualSizeIndex+app.zoomStep] != 0.75 {
		t.Fatal("pinch did not reach lower bound")
	}
	tt.Key(commandKey(), ui.Key0)
	tt.Pinch(x, y, 1.25)
	if app.Session().ZoomStep != 2 || app.page.state.Selection() != selection || app.text != body {
		t.Fatal("pinch after keyboard reset lost zoom, selection or text")
	}
}
