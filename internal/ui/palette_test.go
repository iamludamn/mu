package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPaletteLimitsRecentNotesWhenEmpty(t *testing.T) {
	app, tt := writingTest(t, "# Current")
	base := time.Now().Add(-time.Hour)
	for i := 1; i <= 8; i++ {
		name := fmt.Sprintf("Note %02d.md", i)
		if err := app.files.Create(name, fmt.Sprintf("# Note %02d", i)); err != nil {
			t.Fatal(err)
		}
		stamp := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(filepath.Join(app.files.Dir(), name), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	// Make the current note the newest file to ensure it is still excluded when empty.
	newest := base.Add(20 * time.Minute)
	if err := os.Chtimes(filepath.Join(app.files.Dir(), "A.md"), newest, newest); err != nil {
		t.Fatal(err)
	}
	app.Refresh()
	tt.Frame()

	tt.Key(commandKey(), ui.KeyK)
	got := make([]string, 0, 7)
	for i := 0; i < min(len(app.dialog.results), 7); i++ {
		got = append(got, app.dialog.results[i].title)
	}
	wantPrefix := []string{"Note 08", "Note 07", "Note 06", "New note", "Insert table", "Back to library", "Switch to dark mode"}
	if len(got) != len(wantPrefix) {
		t.Fatalf("top results = %v, want %v", got, wantPrefix)
	}
	for i, want := range wantPrefix {
		if got[i] != want {
			t.Fatalf("result %d = %q, want %q (all: %v)", i, got[i], want, got)
		}
	}

	// Typing a query still finds older notes beyond the top 3.
	tt.Type("Note 01")
	tt.Key(0, ui.KeyEnter)
	if app.current != "Note 01.md" {
		t.Fatalf("opened %q, want Note 01.md", app.current)
	}
}

func TestPaletteNestedThemeAndSoundPages(t *testing.T) {
	app, tt := writingTest(t, "# Hello")
	app.sound.onPlay = func(string, keySoundKind) {}

	tt.Key(commandKey(), ui.KeyK)
	for _, r := range app.dialog.results {
		if r.title == "Use Stone palette" || r.title == "Keyboard sound: Thocky" {
			t.Fatalf("empty top-level palette should not flatten %q", r.title)
		}
	}

	// Open Color palette sub-page, go back with Backspace, then re-open and pick Stone.
	tt.Type("Color palette")
	tt.Key(0, ui.KeyEnter)
	if !app.dialog.open || app.dialog.page != paletteThemes {
		t.Fatalf("expected paletteThemes open, got open=%t page=%d", app.dialog.open, app.dialog.page)
	}
	tt.Key(0, ui.KeyBackspace)
	if !app.dialog.open || app.dialog.page != paletteRoot {
		t.Fatalf("expected Backspace to return to paletteRoot, got open=%t page=%d", app.dialog.open, app.dialog.page)
	}
	tt.Type("Color palette")
	tt.Key(0, ui.KeyEnter)
	tt.Type("Stone")
	tt.Key(0, ui.KeyEnter)
	if app.dialog.open || app.palette.Name != "Stone" {
		t.Fatalf("expected Stone selected and palette closed, got open=%t palette=%s", app.dialog.open, app.palette.Name)
	}

	// Open Keyboard sound sub-page and pick Creamy.
	tt.Key(commandKey(), ui.KeyK)
	tt.Type("Keyboard sound")
	tt.Key(0, ui.KeyEnter)
	if !app.dialog.open || app.dialog.page != paletteSounds {
		t.Fatalf("expected paletteSounds open, got open=%t page=%d", app.dialog.open, app.dialog.page)
	}
	tt.Type("Creamy")
	tt.Key(0, ui.KeyEnter)
	if app.dialog.open || app.Session().KeySound != keySoundCreamy {
		t.Fatalf("expected Creamy selected and palette closed, got open=%t sound=%q", app.dialog.open, app.Session().KeySound)
	}
}
