package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSlashTableHoverGridPicker(t *testing.T) {
	app, tt := writingTest(t, "正文\n\n")
	app.page.state.Select(len(app.text), len(app.text))
	tt.Frame()

	tt.Type("/")
	if _, ok := tt.Find("Insert table menu"); !ok {
		t.Fatal("typing / did not open slash table menu")
	}
	if _, ok := tt.Find("Insert 5x5 table"); !ok {
		t.Fatal("missing 5x5 grid cell")
	}

	// Hover 1x3 cell and verify dimensions update before click.
	cell13, ok := tt.Find("Insert 1x3 table")
	if !ok {
		t.Fatal("missing 1x3 cell")
	}
	tt.Move(cell13.X+cell13.W/2, cell13.Y+cell13.H/2)
	if app.page.slash.rows != 1 || app.page.slash.cols != 3 {
		t.Fatalf("hovered 1x3, got %dx%d", app.page.slash.rows, app.page.slash.cols)
	}
	if err := tt.Click("Insert 1x3 table"); err != nil {
		t.Fatal(err)
	}
	if app.page.slash.open {
		t.Fatal("slash menu stayed open after inserting table")
	}
	if app.page.cell == nil {
		t.Fatal("inserting table did not focus first cell")
	}
	tt.Type("列一")
	if !strings.Contains(app.text, "| 列一 |  |  |\n| --- | --- | --- |\n") {
		t.Fatalf("unexpected 1x3 table: %q", app.text)
	}
	if strings.Contains(app.text, "/") {
		t.Fatalf("slash trigger was not removed: %q", app.text)
	}
}

func TestSlashTableOneByOneAndKeyboardPicker(t *testing.T) {
	app, tt := writingTest(t, "")
	tt.Type("/")
	tt.Type("tab")
	if !app.page.slash.open {
		t.Fatal("expected slash menu to stay open for /tab")
	}
	// Default is 2x2; move up and left to 1x1, then press Enter.
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyLeft)
	if app.page.slash.rows != 1 || app.page.slash.cols != 1 {
		t.Fatalf("got %dx%d, want 1x1", app.page.slash.rows, app.page.slash.cols)
	}
	tt.Key(0, ui.KeyEnter)
	if app.page.cell == nil {
		t.Fatal("Enter did not insert 1x1 table and focus cell")
	}
	tt.Type("单格")
	if !strings.Contains(app.text, "| 单格 |\n| --- |\n") {
		t.Fatalf("unexpected 1x1 table: %q", app.text)
	}
}

func TestSlashMenuDismissAndCodeBlockExclusion(t *testing.T) {
	app, tt := writingTest(t, "")
	tt.Type("/")
	if !app.page.slash.open {
		t.Fatal("expected slash menu open")
	}
	tt.Type("usr")
	if app.page.slash.open {
		t.Fatal("non-matching query /usr should close slash menu")
	}

	tt.Type("\n/")
	if !app.page.slash.open {
		t.Fatal("expected slash menu open on new line")
	}
	tt.Key(0, ui.KeyEscape)
	if app.page.slash.open {
		t.Fatal("Escape should close slash menu")
	}

	// Inside a fenced code block, typing / must not open the slash menu.
	app2, tt2 := writingTest(t, "```sh\n\n```\n")
	app2.page.state.Select(len("```sh\n"), len("```sh\n"))
	tt2.Frame()
	tt2.Type("/")
	if app2.page.slash.open {
		t.Fatal("slash menu must not open inside code block")
	}
}
