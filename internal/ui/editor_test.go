package ui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
)

func TestConflictRecovery(t *testing.T) {
	for _, action := range []string{"discard", "undo", "removed", "delete"} {
		t.Run(action, func(t *testing.T) {
			files, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer files.Close()
			for _, name := range []string{"A.md", "B.md"} {
				if err := files.Create(name, "original"); err != nil {
					t.Fatal(err)
				}
			}
			app, err := New(files, nil, store.Session{})
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(files.Dir(), "A.md")
			if action == "removed" {
				err = os.Remove(p)
			} else {
				err = os.WriteFile(p, []byte("external"), 0o644)
			}
			if err != nil {
				t.Fatal(err)
			}
			app.buffer.Replace(0, 0, "my ")
			if err := app.Flush(); !errors.Is(err, store.ErrConflict) && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected a disk conflict, got %v", err)
			}
			switch action {
			case "undo":
				app.buffer.Replace(0, 3, "")
				app.edited()
			case "delete":
				app.form(deleteItem, app.current)
				app.submit()
			default:
				app.form(discardDraft, app.current)
				app.submit()
			}
			if app.state().Dirty || app.dialog.open {
				t.Fatal(app.state(), app.dialog.message)
			}
			if action == "discard" || action == "undo" {
				if app.current != "A.md" || app.text != "external" {
					t.Fatal(app.current, app.text)
				}
			} else if app.current != "B.md" {
				t.Fatal("missing fallback", app.current)
			}
			if err := app.open("B.md"); err != nil {
				t.Fatal(err)
			}
			if err := app.Flush(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRestoreSessionAndRevealFilteredNote(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, dir := range []string{"field", "field/rain"} {
		if err := files.Mkdir(dir); err != nil {
			t.Fatal(err)
		}
	}
	const nested = "field/rain/audio.md"
	for _, p := range []string{nested, "A.md"} {
		if err := files.Create(p, ""); err != nil {
			t.Fatal(err)
		}
	}
	s := store.Session{Current: nested, Mode: "split", Dark: true, Order: store.ByModified}
	app, err := New(files, nil, s)
	if err != nil || app.Session() != s {
		t.Fatal(app, err)
	}
	*app.branch("field/rain") = false
	app.query = "audio"
	if err := app.open(nested); err != nil {
		t.Fatal(err)
	}
	app.query = ""
	if !*app.branch("field/rain") {
		t.Fatal("selected note hidden after clearing search")
	}
	s.Current, s.Mode, s.Order = "../bad.md", "unknown", 42
	app, err = New(files, nil, s)
	if err != nil || app.current != "A.md" || app.mode != preview || app.order != store.ByName || !app.dark {
		t.Fatal(app, err)
	}
	app.follow("missing.md", ui.Services{})
	if app.notice != "找不到链接的笔记「missing.md」" || app.current != "A.md" {
		t.Fatal(app.notice, app.current)
	}
}

// Exercise the editor, command overlay and file handoff through real MyGo input.
func TestCompositionAndNoteSwitch(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, name := range []string{"现场.md", "归档.md"} {
		if err := files.Create(name, ""); err != nil {
			t.Fatal(err)
		}
	}
	app, err := New(files, nil, store.Session{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Flush()
	tt := ui.NewTester(app.View, 1000, 640)
	tt.Key(ui.Cmd, ui.KeyE)
	if _, active := tt.TextCaret(); !active {
		t.Fatal("edit shortcut did not focus the editor")
	}
	tt.Compose("zhongwen", 8)
	if app.text != "" || app.draft.State().Dirty {
		t.Fatal("preedit was committed to the note")
	}
	tt.Type("中文")
	tt.Key(ui.Cmd, ui.KeyE)
	if !tt.HasText("中文") || !tt.HasText("UNSAVED") {
		t.Fatal("split view did not render the committed text")
	}
	tt.Key(ui.Cmd, ui.KeyE)
	tt.Key(ui.Cmd, ui.KeyE)
	tt.Command("undo")
	if app.text != "" {
		t.Fatalf("undo after changing modes: %q", app.text)
	}
	tt.Command("redo")
	if app.text != "中文" {
		t.Fatalf("redo after changing modes: %q", app.text)
	}
	old := app.current
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("现m")
	tt.Key(0, ui.KeyEnter)
	if app.current != "现场.md" || app.text != "" {
		t.Fatalf("palette opened %q with %q", app.current, app.text)
	}
	got, err := files.Read(old)
	if err != nil || got != "中文" {
		t.Fatalf("switched before flushing %q: %q, %v", old, got, err)
	}
}

func TestFlushIncludesNativeCommitBeforeNextFrame(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if err := files.Create("temp.md", ""); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{})
	if err != nil {
		t.Fatal(err)
	}
	app.buffer.Replace(0, 0, "最后一次输入")
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if text, err := files.Read("temp.md"); err != nil || text != "最后一次输入" {
		t.Fatal(text, err)
	}
}
