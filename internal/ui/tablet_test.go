package ui

import (
	"testing"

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
	app.layout.touch = true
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

	if app.pinnedSidebar() || app.drawer {
		t.Fatal("portrait sidebar took space from the document")
	}
	for _, target := range []string{"折叠或展开侧栏", "编辑", "分屏", "预览", "切换到暗色主题"} {
		r := bounds(target)
		if r.W < 44 || r.H < 44 || r.Y < 24 {
			t.Fatalf("touch target %q: %+v", target, r)
		}
	}
	track := bounds("显示模式")
	if track.Y-24 < 4 || 24+app.barHeight()-(track.Y+track.H) < 4 {
		t.Fatalf("mode control touches header edge: %+v", track)
	}
	tap("折叠或展开侧栏")
	drawer := bounds("浏览笔记")
	if drawer.Y != 0 || drawer.H != 1133 {
		t.Fatalf("drawer did not cover safe-area edges: %+v", drawer)
	}
	tap("B.md")
	if app.current != "B.md" || app.drawer {
		t.Fatal("selecting a note did not dismiss the drawer")
	}
	tap("分屏")
	source, rendered := bounds("Markdown 原文"), bounds("Markdown 预览")
	if source.Y+source.H > rendered.Y+1 || source.W < 600 {
		t.Fatalf("portrait panes: source %+v, preview %+v", source, rendered)
	}
	tap("Markdown 原文")
	tt.Type("一段未完成的文字")
	tt.SetSize(1133, 744)
	source, rendered = bounds("Markdown 原文"), bounds("Markdown 预览")
	if !app.pinnedSidebar() || source.X+source.W > rendered.X+1 || source.H < 580 {
		t.Fatalf("landscape panes: source %+v, preview %+v", source, rendered)
	}
	if !tt.HasText("一段未完成的文字") || app.current != "B.md" || app.mode != split {
		t.Fatal("rotation lost the active draft or its view mode")
	}
	tt.SetSize(430, 744)
	tt.SetInsets(24, 0, 328, 0)
	tap("折叠或展开侧栏")
	bar := bounds("命令面板")
	if bar.Y+bar.H > 744-328 {
		t.Fatalf("drawer action behind keyboard: %+v", bar)
	}
	tap("命令面板")
	r := bounds("匹配结果")
	if r.Y < 24 || r.Y+r.H > 744-328 {
		t.Fatalf("commands hidden by keyboard: %+v", r)
	}
	tt.Type("A.md")
	tap("A.md")
	body, err := files.Read("B.md")
	if app.current != "A.md" || body != "一段未完成的文字" || err != nil {
		t.Fatalf("switched to %q, saved %q, err %v", app.current, body, err)
	}
	tt.SetInsets(24, 0, 20, 0)
	tap("折叠或展开侧栏")
	tap("新建笔记")
	tt.Type("C")
	tt.SetInsets(24, 0, 328, 0)
	create := bounds("创建")
	x, y := create.X+create.W/2, create.Y+create.H/2
	tt.FingerDown(x, y)
	if _, focused := tt.TextCaret(); !focused {
		// UIKit withdraws the keyboard when a press takes focus from the field.
		tt.SetInsets(24, 0, 20, 0)
	}
	tt.FingerUp(x, y)
	if app.current != "C.md" || app.dialog.open || app.drawer {
		t.Fatal("one tap with the keyboard up did not create and open the note")
	}
}

func TestCompactPreviewTableAndDarkTasks(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if _, err := files.Prepare(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Mode: "split", Dark: true})
	if err != nil {
		t.Fatal(err)
	}
	app.layout.touch = true
	tt := ui.NewTester(app.View, 1133, 744)
	right, ok := tt.Find("Markdown 预览")
	cell, found := tt.Find("回听记录")
	if !ok || !found || cell.X+cell.W > right.X+right.W-22 {
		t.Fatalf("table outside the preview: last header %+v, pane %+v", cell, right)
	}
	if app.md.Theme != theme.Dark.NarrowMarkdown || app.md.Theme.Checkbox != theme.Blue {
		t.Fatal("narrow preview or dark checkbox style lost")
	}
	tt.SetSize(1500, 900)
	if app.md.Theme != theme.Dark.Markdown {
		t.Fatal("wide pane did not recover full table spacing")
	}
}
