package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
)

func TestTimelineCalendarAndGrid(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, loc)
	dates := datesAt(day.Add(12 * time.Hour))
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{day, "今天"}, {day.Add(-time.Minute), "昨天"}, {day.AddDate(0, 0, -1), "昨天"},
		{day.AddDate(0, 0, -7), "过去 7 天"}, {day.AddDate(0, 0, -7).Add(-time.Second), "过去 30 天"},
		{day.AddDate(0, 0, -30), "过去 30 天"}, {day.AddDate(0, 0, -31), "10 月"}, {day.AddDate(-1, 0, 0), "2025 年"},
	} {
		if got := dates.group(tc.at.UTC()); got != tc.want {
			t.Fatalf("%v: %q, want %q", tc.at, got, tc.want)
		}
	}
	notes := []store.Entry{{Modified: day}, {Modified: day.Add(-time.Hour)}, {Modified: day.Add(-2 * time.Hour)}, {Modified: day.AddDate(0, 0, -8)}}
	grid := libraryGrid{}
	want := []libraryRow{{"今天", -1, 1}, {"昨天", 1, 3}, {"过去 30 天", 3, 4}}
	if got := grid.arrange(notes, 2, store.ByModified, dates); !slices.Equal(got, want) {
		t.Fatalf("card groups: %+v", got)
	}
	rows := grid.arrange(notes, 1, store.ByModified, dates)
	if len(rows) != 5 || rows[1].heading != "" || rows[2].heading != "昨天" {
		t.Fatal(rows)
	}
	rows = grid.arrange(notes, 1, store.ByModified, datesAt(day.AddDate(0, 0, 1)))
	if rows[1].heading != "昨天" {
		t.Fatal("did not roll over at midnight", rows)
	}
	future := store.Entry{Modified: day.AddDate(1, 0, 0)}
	grid = libraryGrid{}
	rows = grid.arrange([]store.Entry{future, notes[0]}, 2, store.ByModified, dates)
	if !slices.Equal(rows, []libraryRow{{"", -1, 0}, {"未来日期", 0, 1}, {"今天", 1, 2}}) {
		t.Fatal("a future timestamp displaced the blank note or duplicated Today", rows)
	}
	for _, tc := range []struct {
		at   time.Time
		want string
	}{{day, "00:00"}, {day.Add(-time.Minute), "昨天 23:59"}, {dates.tomorrow, "11-03"}, {future.Modified, "2027-11-02"}} {
		if got := dates.stamp(tc.at.UTC()); got != tc.want {
			t.Fatalf("%v: %q, want %q", tc.at, got, tc.want)
		}
	}
}

func TestQuickCreateAndChronology(t *testing.T) {
	a, tt := writingTest(t, "上次的正文")
	a.order = store.ByModified
	old := time.Now().AddDate(0, 0, -2)
	if err := os.Chtimes(filepath.Join(a.files.Dir(), "A.md"), old, old); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	a.showHome()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("新建笔记")
	first := a.current
	if _, focused := tt.TextCaret(); !focused || a.home || a.dialog.open || a.text != "" || first == "A.md" {
		t.Fatal("empty card did not immediately enter writing")
	}
	tt.Type("# 午后的河岸\n\n等潮水退下。")
	click("新建笔记")
	if first == a.current || a.text != "" || a.catalog[first].Title() != "午后的河岸" {
		t.Fatal("compose from editor", a.current, a.catalog[first].Title())
	}
	if body, err := a.files.Read(first); err != nil || body != "# 午后的河岸\n\n等潮水退下。" {
		t.Fatal(body, err)
	}
	tt.Key(commandKey(), ui.KeyN)
	tt.Type("小记")
	tt.Key(commandKey(), ui.KeyK)
	tt.Type("new")
	tt.Key(0, ui.KeyEnter)
	if a.text != "" || a.home || a.dialog.open || len(a.catalog) != 5 {
		t.Fatal("keyboard and palette should use one-step creation", a.current, a.text, len(a.catalog))
	}
	click("返回首页")
	click("列表")
	click("A.md")
	tt.Type("更新")
	click("返回首页")
	if a.library[0].Path != "A.md" {
		t.Fatalf("edited note did not move to the top: %v", a.library)
	}
	if err := os.Chtimes(filepath.Join(a.files.Dir(), "A.md"), old, old); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()
	if !a.catalog["A.md"].Modified.Equal(old) || a.library[0].Path == "A.md" {
		t.Fatal("a previous autosave masked an external change to the modification time")
	}
	click("A.md")
	tt.Type("待存")
	if err := os.WriteFile(filepath.Join(a.files.Dir(), "A.md"), []byte("外部编辑"), 0644); err != nil {
		t.Fatal(err)
	}
	click("新建笔记")
	if a.current != "A.md" || !errors.Is(a.state().Err, store.ErrConflict) || len(a.catalog) != 5 {
		t.Fatal("starting a note abandoned a conflicted draft", a.current, a.state())
	}
}
