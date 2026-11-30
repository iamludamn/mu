package ui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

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
	for _, label := range []string{"New note", "Back to library", "Mark complete"} {
		r, ok := tt.Find(label)
		if !ok || r.W < 43.9 || r.H < 43.9 {
			t.Fatalf("%s at 75%%: %+v", label, r)
		}
	}
}
