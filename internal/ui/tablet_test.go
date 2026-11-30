package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"strings"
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

	if app.pinnedSidebar() || app.drawer {
		t.Fatal("portrait sidebar took space from the document")
	}
	for _, target := range []string{"折叠或展开侧栏", "切换到暗色主题"} {
		r := bounds(target)
		if r.W < 44 || r.H < 44 || r.Y < 24 {
			t.Fatalf("touch target %q: %+v", target, r)
		}
	}
	for _, name := range []string{"分屏", "预览", "显示模式", "SAVED", "無"} {
		if _, ok := tt.Find(name); ok {
			t.Fatalf("obsolete control %q still visible", name)
		}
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
	bodyRect := bounds("笔记正文")
	if bodyRect.W < 600 || bodyRect.Y > 125 {
		t.Fatalf("portrait body %+v", bodyRect)
	}
	tap("笔记正文")
	tt.Type("一段未完成的文字")
	tt.SetSize(1133, 744)
	bodyRect = bounds("笔记正文")
	if !app.pinnedSidebar() || bodyRect.X < 240 || bodyRect.H < 575 || bodyRect.W > 700 {
		t.Fatalf("landscape body %+v", bodyRect)
	}
	if app.text != "一段未完成的文字" || app.current != "B.md" {
		t.Fatal("rotation lost the active draft")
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

func TestTouchTableAndTasksInWritingSurface(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	const src = "# 表格\n\n| 位置 | 回听记录 |\n| --- | --- |\n| 书店 | 雨声 |\n\n- [ ] 归档\n"
	if err := files.Create("A.md", src); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Dark: true})
	if err != nil {
		t.Fatal(err)
	}
	app.layout.touch, app.focusEditor = true, false
	tt := ui.NewTester(app.View, 744, 1133)
	for _, width := range []int{744, 430, 1133} {
		tt.SetSize(width, 744)
		body, ok := tt.Find("笔记正文")
		cell, found := tt.Find("回听记录")
		if !ok || !found || cell.W == 0 || cell.X+cell.W > body.X+body.W {
			t.Fatalf("table at %d: cell %+v, body %+v", width, cell, body)
		}
	}
	tt.Click("标记为完成")
	if !strings.Contains(app.text, "- [x] 归档") {
		t.Fatal("task did not update Markdown", app.text)
	}
	tt.Click("雨声")
	tt.Type("小")
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	got, err := files.Read("A.md")
	if err != nil || !strings.Contains(got, "| 书店 | 小雨声 |") {
		t.Fatalf("editing a table cell: %q %v", got, err)
	}
}
