package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
)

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
	app, err := New(files, nil)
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
	app, err := New(files, nil)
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
