package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func TestTabletRotationAndTouchNavigation(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, name := range []string{"A.md", "B.md"} {
		if err := files.Create(name, ""); err != nil {
			t.Fatal(err)
		}
	}
	app, err := New(files, nil, store.Session{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Flush()
	app.layout.touch, app.focusEditor = true, false
	tt := ui.NewTester(app.View, 744, 1133)
	tt.SetInsets(24, 0, 20, 0)
	bounds := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.W == 0 || r.H == 0 {
			t.Fatalf("%q not visible: %+v", name, r)
		}
		return r
	}
	tap := func(name string) {
		t.Helper()
		r := bounds(name)
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.FingerDown(x, y)
		tt.FingerUp(x, y)
	}

	if !app.home || app.list {
		t.Fatal("fresh workspace should open on cards")
	}
	card := bounds("B.md")
	if card.H < 160 {
		t.Fatal("card too short", card)
	}
	tap("List")
	if !app.list || bounds("B.md").H >= card.H {
		t.Fatal("list did not condense the notes")
	}
	tap("B.md")
	if app.home || app.current != "B.md" {
		t.Fatal("note did not open")
	}
	for _, name := range []string{"Switch notes", "Back to library"} {
		r := bounds(name)
		if r.W < 44 || r.H < 44 || (r.X > 744/2) != (name == "Switch notes") || r.Y < 24 {
			t.Fatalf("note navigation %s: %+v", name, r)
		}
	}
	for _, name := range []string{"Sidebar", "Toggle sidebar", "Search notes", "0 words", "UNSAVED"} {
		if _, ok := tt.Find(name); ok {
			t.Fatalf("%q on writing surface", name)
		}
	}
	if _, ok := tt.Find("Outline sidebar"); ok {
		t.Fatal("outline should start collapsed")
	}
	tap("Note body")
	tt.Type("An unfinished sentence")
	tt.SetSize(1133, 744)
	body := bounds("Note body")
	centeredX := float32(1133-theme.Measure) / 2
	if body.W != theme.Measure || body.X < centeredX-1 || body.X > centeredX+1 || body.H < 550 {
		t.Fatalf("landscape body %+v", body)
	}
	tap("Switch notes")
	menu := bounds("Recent notes")
	if menu.X < 1133/2 || menu.Y < 24 || menu.X+menu.W > 1133 {
		t.Fatal("unanchored switcher", menu)
	}
	tap("A.md")
	if app.current != "A.md" || app.picker {
		t.Fatal("switching via recents failed")
	}
	if text, err := files.Read("B.md"); err != nil || text != "An unfinished sentence" {
		t.Fatal(text, err)
	}
	tap("Back to library")
	if !app.home || !app.list {
		t.Fatal("home lost chosen view")
	}
	old := time.Now().AddDate(0, 0, -9)
	file := filepath.Join(files.Dir(), "B.md")
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	app.Refresh()
	tt.Frame()
	tap("A.md")
	tap("Switch notes")
	if bounds("New note").Y >= bounds("A.md").Y || bounds("A.md").Y >= bounds("B.md").Y {
		t.Fatal("expected new note followed by notes in descending edit time")
	}
	if _, ok := tt.Find("Previous 30 days"); ok {
		t.Fatal("unexpected date grouping in note switcher")
	}
	tap("Switch notes")
	if app.picker {
		t.Fatal("switcher did not toggle closed")
	}
	tap("Back to library")
	tt.SetSize(430, 744)
	tt.SetInsets(24, 0, 328, 0)
	tap("New note")
	first := app.current
	if first == "" || app.text != store.NewNoteBody || app.dialog.open || app.home {
		t.Fatal("blank row did not open an empty note")
	}
	tt.Type("First snow")
	tap("Switch notes")
	tap("New note")
	if "First snow.md" == app.current || app.home || app.dialog.open || app.text != store.NewNoteBody {
		t.Fatal("editor compose button did not open a second note")
	}
	if body, err := files.Read("First snow.md"); err != nil || body != "# First snow" {
		t.Fatal("new note focus or previous note save failed", body, err)
	}
	tap("Back to library")
	restored, err := New(files, nil, app.Session())
	if err != nil || !restored.home || !restored.list || restored.current != app.current {
		t.Fatal("home view did not survive restart", err)
	}

}

func TestTouchTableAndTasksInWritingSurface(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	const src = "# Table\n\n| Place | Listening notes |\n| --- | --- |\n| Bookshop | Rain |\n\n- [ ] Archive\n"
	if err := files.Create("A.md", src); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	app.layout.touch, app.focusEditor = true, false
	tt := ui.NewTester(app.View, 744, 1133)
	for _, width := range []int{744, 430, 1133} {
		tt.SetSize(width, 744)
		body, ok := tt.Find("Note body")
		cell, found := tt.Find("Listening notes")
		if !ok || !found || cell.W == 0 || cell.X+cell.W > body.X+body.W {
			t.Fatalf("table at %d: cell %+v, body %+v", width, cell, body)
		}
	}
	tt.Click("Mark complete")
	if !strings.Contains(app.text, "- [x] Archive") {
		t.Fatal("task did not update Markdown", app.text)
	}
	tt.Click("Rain")
	tt.Key(commandKey(), ui.KeyLeft)
	tt.Type("Light ")
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	got, err := files.Read("A.md")
	if err != nil || !strings.Contains(got, "| Bookshop | Light Rain |") {
		t.Fatalf("editing a table cell: %q %v", got, err)
	}
}

func TestHomeSearchAndFileActions(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if err = files.Mkdir("Field"); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{"Notebook.md": "Sea breeze", "Field/Notebook.md": "Play back the soundscape"} {
		if err = files.Create(name, raw); err != nil {
			t.Fatal(err)
		}
	}
	a, err := New(files, nil, store.Session{})
	if err != nil {
		t.Fatal(err)
	}
	a.layout.touch = true
	tt := ui.NewTester(a.View, 390, 844)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	menu := func(trigger, item string) {
		t.Helper()
		click(trigger)
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatal(err)
		}
	}
	click("Search notes")
	tt.Type("soundscape")
	if len(a.library) != 1 || a.library[0].Path != "Field/Notebook.md" {
		t.Fatal(a.library)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	menu("Filter by folder", "Field")
	if a.parentDir() != "Field" || len(a.library) != 1 {
		t.Fatal("folder selection", a.library)
	}
	click("Field/Notebook.md")
	click("Switch notes")
	if _, ok := tt.Find("Notebook.md"); !ok {
		t.Fatal("recent menu inherited home filters")
	}
	click("Notebook.md")
	click("Back to library")
	menu("Field/Notebook.md actions", "Rename")
	tt.Type("Echo")
	click("Save")
	if a.dialog.open || len(a.library) != 1 || a.library[0].Path != "Field/Echo.md" {
		t.Fatal("rename", a.dialog.message, a.library)
	}
	menu("Field/Echo.md actions", "Delete…")
	click("Cancel")
	if _, err = files.Read("Field/Echo.md"); err != nil {
		t.Fatal("cancel deleted file", err)
	}
	menu("Field/Echo.md actions", "Delete…")
	click("Delete")
	if len(a.library) != 0 || !a.home {
		t.Fatal(a.library)
	}
	click("New note")
	tt.Type("New draft")
	if filepath.Dir(a.current) != "Field" || a.home || a.text != "# New draft" || a.catalog[a.current].Title() != "New draft" {
		t.Fatal(a.current)
	}
	click("Back to library")
	if len(a.library) != 1 || a.library[0].Title() != "New draft" {
		t.Fatal("new note missing from folder", a.library)
	}
}

func TestHoldNoteForActions(t *testing.T) {
	for _, view := range []string{"Cards", "List"} {
		t.Run(view, func(t *testing.T) {
			app, tt := writingTest(t, "A field note")
			app.layout.touch = true
			tt.SetSize(744, 1133)
			if err := tt.Click("Back to library"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(view); err != nil {
				t.Fatal(err)
			}
			r, ok := tt.Find("A.md")
			if !ok {
				t.Fatal("note missing")
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			tt.FingerDown(x, y)
			tt.Advance(650 * time.Millisecond)
			tt.FingerUp(x, y)
			if err := tt.ChooseMenuItem("Delete…"); err != nil {
				t.Fatal(err)
			}
			if !app.home || !app.dialog.open || app.dialog.kind != deleteItem {
				t.Fatal("expected delete confirmation over library")
			}
			if err := tt.Click("Cancel"); err != nil {
				t.Fatal(err)
			}
			if _, err := app.files.Read("A.md"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSwipeFromWritingEdge(t *testing.T) {
	a, tt := writingTest(t, "Draft")
	a.layout.touch = true
	tt.SetSize(744, 1133)
	tt.Type(" updated")
	want := a.text
	swipe := func(x, y, dx, dy float32) {
		tt.FingerDown(x, y)
		tt.FingerMove(x+dx, y+dy)
		tt.FingerUp(x+dx, y+dy)
	}
	swipe(4, 250, 16, 0)
	swipe(4, 250, 8, 120)
	swipe(180, 250, 120, 4)
	if a.home {
		t.Fatal("non-edge or incomplete gesture navigated")
	}
	swipe(4, 250, 120, 4)
	if !a.home {
		t.Fatal("edge swipe did not return to library")
	}
	if got, err := a.files.Read("A.md"); err != nil || got != want {
		t.Fatal(got, err)
	}
}

func TestTabletDismissKeyboardKeepsNoteOpen(t *testing.T) {
	app, tt := writingTest(t, "Rain")
	app.layout.touch = true
	tt.SetSize(430, 744)
	if err := tt.Click("Note body"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" on the roof")
	want := app.text
	if err := tt.Click("Dismiss keyboard"); err != nil {
		t.Fatal(err)
	}
	if app.home || app.page.state.Focused() || app.picker || app.text != want {
		t.Fatal("dismissing keyboard must finish editing in place")
	}
	if err := tt.Click("Note body"); err != nil {
		t.Fatal(err)
	}
	if !app.page.state.Focused() {
		t.Fatal("tap should resume editing")
	}
}
