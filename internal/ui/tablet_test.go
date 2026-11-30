package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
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
	tap("列表")
	if !app.list || bounds("B.md").H >= card.H {
		t.Fatal("list did not condense the notes")
	}
	tap("B.md")
	if app.home || app.current != "B.md" {
		t.Fatal("note did not open")
	}
	for _, name := range []string{"切换笔记", "新建笔记", "返回首页"} {
		r := bounds(name)
		if r.W < 44 || r.H < 44 || r.X < 744/2 || r.Y < 24 {
			t.Fatalf("note navigation %s: %+v", name, r)
		}
	}
	for _, name := range []string{"笔记侧栏", "折叠或展开侧栏", "搜索笔记", "0 字", "UNSAVED", "切换到暗色主题"} {
		if _, ok := tt.Find(name); ok {
			t.Fatalf("%q on writing surface", name)
		}
	}
	tap("笔记正文")
	tt.Type("一段未完成的文字")
	tt.SetSize(1133, 744)
	body := bounds("笔记正文")
	if body.W != 700 || body.X < 215 || body.X > 218 || body.H < 575 {
		t.Fatalf("landscape body %+v", body)
	}
	tap("切换笔记")
	menu := bounds("最近笔记")
	if menu.X < 1133/2 || menu.Y < 24 || menu.X+menu.W > 1133 {
		t.Fatal("unanchored switcher", menu)
	}
	tap("A.md")
	if app.current != "A.md" || app.picker {
		t.Fatal("switching via recents failed")
	}
	if text, err := files.Read("B.md"); err != nil || text != "一段未完成的文字" {
		t.Fatal(text, err)
	}
	tap("返回首页")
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
	tap("切换笔记")
	bounds("今天")
	bounds("过去 30 天")
	tap("切换笔记")
	if app.picker {
		t.Fatal("switcher did not toggle closed")
	}
	tap("返回首页")
	tt.SetSize(430, 744)
	tt.SetInsets(24, 0, 328, 0)
	tap("新建笔记")
	first := app.current
	if first == "" || app.text != "" || app.dialog.open || app.home {
		t.Fatal("blank row did not open an empty note")
	}
	tt.Type("# 初雪")
	tap("新建笔记")
	if first == app.current || app.home || app.dialog.open || app.text != "" {
		t.Fatal("editor compose button did not open a second note")
	}
	if body, err := files.Read(first); err != nil || body != "# 初雪" {
		t.Fatal("new note focus or previous note save failed", body, err)
	}
	tap("返回首页")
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
	const src = "# 表格\n\n| 位置 | 回听记录 |\n| --- | --- |\n| 书店 | 雨声 |\n\n- [ ] 归档\n"
	if err := files.Create("A.md", src); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Dark: true, Current: "A.md"})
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

func TestHomeSearchAndFileActions(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if err = files.Mkdir("现场"); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{"随记.md": "海风", "现场/随记.md": "回听声场"} {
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
	click("搜索笔记")
	tt.Type("声场")
	if len(a.library) != 1 || a.library[0].Path != "现场/随记.md" {
		t.Fatal(a.library)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	menu("文件夹筛选", "现场")
	if a.parentDir() != "现场" || len(a.library) != 1 {
		t.Fatal("folder selection", a.library)
	}
	click("现场/随记.md")
	click("切换笔记")
	if _, ok := tt.Find("随记.md"); !ok {
		t.Fatal("recent menu inherited home filters")
	}
	click("随记.md")
	click("返回首页")
	menu("现场/随记.md 的操作", "重命名")
	tt.Type("回声")
	click("保存")
	if a.dialog.open || len(a.library) != 1 || a.library[0].Path != "现场/回声.md" {
		t.Fatal("rename", a.dialog.message, a.library)
	}
	menu("现场/回声.md 的操作", "删除…")
	click("取消")
	if _, err = files.Read("现场/回声.md"); err != nil {
		t.Fatal("cancel deleted file", err)
	}
	menu("现场/回声.md 的操作", "删除…")
	click("删除")
	if len(a.library) != 0 || !a.home {
		t.Fatal(a.library)
	}
	click("新建笔记")
	tt.Type("新稿")
	if filepath.Dir(a.current) != "现场" || a.home || a.text != "新稿" || a.catalog[a.current].Title() != "新稿" {
		t.Fatal(a.current)
	}
	click("返回首页")
	if len(a.library) != 1 || a.library[0].Title() != "新稿" {
		t.Fatal("new note missing from folder", a.library)
	}
}
