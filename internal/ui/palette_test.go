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
