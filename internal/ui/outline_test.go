package ui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestOutlineIndexesRenderedHeadingsAndJumps(t *testing.T) {
	for _, width := range []int{759, 760} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			gap := strings.Repeat("Riverbank.\n\n", 36)
			a, tt := writingTest(t, "# Walk\n\n```md\n## Code sample\n```\n\n"+gap+"River **notes**\n------------\n\n### Bridge\n\n"+gap+"## Bridge\n\n"+gap)
			tt.SetSize(width, 800)
			headings := a.page.headings
			if len(headings) != 4 || headings[1].title != "River notes" || headings[1].level != 2 || headings[2].title != "Bridge" || headings[3].title != "Bridge" || headings[2].line >= headings[3].line {
				t.Fatalf("unexpected outline: %+v", headings)
			}
			selection := a.page.state.Selection()
			tt.Key(commandKey()|ui.Shift, ui.KeyO)
			if err := tt.Click("River notes"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if st := &a.page.state; st.ScrollY() != st.LineTop(headings[1].line) || st.Selection() != selection || a.sidebarOpen != (width == 760) {
				t.Fatalf("jump: scroll=%v want=%v selection=%+v open=%t", st.ScrollY(), st.LineTop(headings[1].line), st.Selection(), a.sidebarOpen)
			}
			if width == 760 {
				active, ok := tt.AccessByRole(ui.RoleButton, "River notes")
				if !ok || active.Current != ui.CurrentLocation {
					t.Fatalf("visible heading should be selected: %+v", active)
				}
			}
		})
	}
}

func TestOutlineReflectsUnsavedEdits(t *testing.T) {
	_, tt := writingTest(t, "")
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	if _, ok := tt.Find("No headings"); !ok {
		t.Fatal(tt.Menu())
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Note body"); err != nil {
		t.Fatal(err)
	}
	tt.Type("# Fresh title")
	if err := tt.Click(outlineToggleLabel); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Fresh title"); !ok {
		t.Fatal(tt.Menu())
	}
}

func TestTouchOutlineJumpKeepsKeyboardDismissed(t *testing.T) {
	a, tt := writingTest(t, "# Walk\n\n"+strings.Repeat("Field recording.\n\n", 50)+"## Next stop\n\n"+strings.Repeat("Riverbank.\n\n", 50))
	a.layout.touch = true
	tt.SetSize(480, 740)
	tap := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok || r.H < 44 {
			t.Fatalf("missing touch target %q: %+v", label, r)
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.FingerDown(x, y)
		tt.FingerUp(x, y)
	}
	tap("Dismiss keyboard")
	tap(outlineToggleLabel)
	tap(outlineToggleLabel)
	if a.sidebarOpen || a.page.state.Focused() {
		t.Fatal("the side button should close the touch drawer without opening the keyboard")
	}
	tap(outlineToggleLabel)
	tap("Close outline")
	if a.sidebarOpen || a.page.state.Focused() {
		t.Fatal("dismiss should restore reading")
	}
	tap(outlineToggleLabel)
	tap("Next stop")
	if a.sidebarOpen || a.page.state.Focused() || a.page.state.ScrollY() != a.page.state.LineTop(a.page.headings[1].line) {
		t.Fatal("touch jump did not return to the target in reading mode")
	}
}

func TestNoteLayers(t *testing.T) {
	for _, tc := range []struct {
		width int
		touch bool
		openX float32
	}{{900, false, 232}, {620, false, 264}, {900, true, 264}, {280, true, 224}} {
		t.Run(fmt.Sprintf("%d/touch=%t", tc.width, tc.touch), func(t *testing.T) {
			a, tt := writingTest(t, "# Walk\n\n## Bridge")
			a.layout.touch = tc.touch
			tt.SetSize(tc.width, 700)
			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			closed := bounds("Note sheet")
			closedToggle := bounds(outlineToggleLabel)
			closedMeasure := a.page.last.width
			if closed != (ui.Rect{X: 8, Y: 8, W: float32(tc.width) - 16, H: 684}) {
				t.Fatalf("collapsed sheet = %+v", closed)
			}
			if _, ok := tt.Find("Outline sidebar"); ok || a.sidebarOpen {
				t.Fatal("outline is visible by default")
			}
			if closedToggle.X != closed.X+1 || closedToggle.Y+closedToggle.H/2 != closed.Y+closed.H/2 ||
				closedToggle.X+closedToggle.W > bounds("Note body").X {
				t.Fatalf("toggle %+v does not sit in the center of the sheet's left margin %+v", closedToggle, closed)
			}
			if tc.touch && (closedToggle.W < 44 || closedToggle.H < 44) {
				t.Fatalf("touch toggle is too small: %+v", closedToggle)
			}
			if err := tt.Click(outlineToggleLabel); err != nil {
				t.Fatal(err)
			}
			sheet, sidebar := bounds("Note sheet"), bounds("Outline sidebar")
			slideOver := tc.touch || tc.width < 760
			wantWidth := float32(tc.width) - tc.openX - 8
			if slideOver {
				// The tester clips bounds at the window edge. The prose
				// measure still comes from the full sheet width.
				wantWidth = float32(tc.width) - tc.openX
				if a.page.last.width != closedMeasure {
					t.Fatalf("slide-over rewrapped the note: %.1f → %.1f", closedMeasure, a.page.last.width)
				}
			}
			if sheet.X != tc.openX || sheet.W != wantWidth || sheet.Y != closed.Y || sheet.H != closed.H ||
				sidebar != (ui.Rect{W: tc.openX, H: 700}) {
				t.Fatalf("open sheet = %+v, sidebar = %+v", sheet, sidebar)
			}
			openToggle := bounds(outlineToggleLabel)
			if openToggle.X-sheet.X != closedToggle.X-closed.X || openToggle.Y != closedToggle.Y {
				t.Fatalf("toggle %+v did not follow the sheet %+v", openToggle, sheet)
			}
			if !slideOver {
				body := bounds("Note body")
				if body.X+body.W/2 != sheet.X+sheet.W/2 {
					t.Fatalf("body %+v is not centered in sheet %+v", body, sheet)
				}
			}
			pixels := tt.Image()
			if got := pixels.RGBAAt(2, 300); got != (color.RGBA{238, 238, 239, 255}) {
				t.Fatalf("shell = %v", got)
			}
			if got := pixels.RGBAAt(int(sheet.X)+12, 300); got != (color.RGBA{255, 255, 255, 255}) {
				t.Fatalf("sheet = %v", got)
			}
			if slideOver && !tc.touch {
				tt.ClickAt(sheet.X+30, 300)
			} else {
				tt.Key(0, ui.KeyEscape)
			}
			if _, ok := tt.Find("Outline sidebar"); ok || bounds("Note sheet") != closed {
				t.Fatal("dismiss did not restore the collapsed layout")
			}
		})
	}
}

func TestOutlineWrapsLongTitlesAndSeparatesChapters(t *testing.T) {
	long := "墙上那只始终停在七点零六分的钟"
	_, tt := writingTest(t, "# 渡口的钟\n\n## 去程\n\n### 候船室\n\n#### "+long+"\n\n#### 水声\n\n## 回程\n")
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	wrapped, ok := tt.Find(long)
	short, _ := tt.Find("水声")
	chapter, _ := tt.Find("回程")
	if !ok || wrapped.H <= short.H || short.Y < wrapped.Y+wrapped.H || chapter.Y < short.Y+short.H+8 {
		t.Fatalf("outline rows: wrapped=%+v short=%+v chapter=%+v", wrapped, short, chapter)
	}
}

func TestOutlineScrollsLongHeadingList(t *testing.T) {
	var source strings.Builder
	for i := range 80 {
		fmt.Fprintf(&source, "## Heading %02d\n\nParagraph.\n\n", i)
	}
	a, tt := writingTest(t, source.String())
	tt.SetSize(760, 800)
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	panel, ok := tt.Find("Outline headings")
	if !ok {
		t.Fatal("missing heading list")
	}
	tt.Scroll(panel.X+50, panel.Y+50, 0, 330)
	if err := tt.Click("Heading 30"); err != nil {
		t.Fatal(err)
	}
	if !a.sidebarOpen || a.page.state.ScrollY() != a.page.state.LineTop(a.page.headings[30].line) {
		t.Fatal("scrolled heading did not jump and stay open")
	}
}

func TestOutlineTicksAndHeadingHover(t *testing.T) {
	gap := strings.Repeat("Notes from the river.\n\n", 25)
	_, tt := writingTest(t, "# Walk\n\n## Ferry\n\n"+gap+"## Bridge\n\n"+gap+"## Town\n\n"+gap)
	ticks := func() []uint8 {
		t.Helper()
		r, ok := tt.Find(outlineToggleLabel)
		if !ok {
			t.Fatal("missing outline toggle")
		}
		pixels := tt.Image()
		x := int(r.X + r.W/2)
		var runs []uint8
		var drawing bool
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			red := pixels.RGBAAt(x, y).R
			if red >= 230 {
				drawing = false
				continue
			}
			if !drawing {
				runs = append(runs, red)
			} else {
				runs[len(runs)-1] = min(runs[len(runs)-1], red)
			}
			drawing = true
		}
		return runs
	}
	if got := ticks(); len(got) != 4 || got[0] >= got[1] {
		t.Fatalf("expected four horizontal ticks with the first emphasized: %v", got)
	}
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	if err := tt.Click("Bridge"); err != nil {
		t.Fatal(err)
	}
	if got := ticks(); len(got) != 4 || got[2] >= got[0] || got[2] >= got[3] {
		t.Fatalf("expected the tick to follow the jump to Bridge: %v", got)
	}
	tt.Move(400, 40)
	tt.Advance(200 * time.Millisecond)
	hover := func(label string) (rest, mid, end color.RGBA) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing heading %q", label)
		}
		x, y := int(r.X+r.W)-10, int(r.Y+r.H/2)
		rest = tt.Image().RGBAAt(x, y)
		tt.Move(float32(x), float32(y))
		tt.Advance(55 * time.Millisecond)
		mid = tt.Image().RGBAAt(x, y)
		tt.Advance(150 * time.Millisecond)
		end = tt.Image().RGBAAt(x, y)
		return rest, mid, end
	}
	activeRest, activeMid, activeEnd := hover("Bridge")
	otherRest, otherMid, otherEnd := hover("Ferry")
	if activeRest != otherRest || activeMid != otherMid || activeEnd != otherEnd ||
		activeRest.R <= activeMid.R || activeMid.R <= activeEnd.R {
		t.Fatalf("heading hover should fade the same way: current %v → %v → %v, other %v → %v → %v", activeRest, activeMid, activeEnd, otherRest, otherMid, otherEnd)
	}
}

func TestOutlineToggleHoverAnimatesTickWidth(t *testing.T) {
	a := writingApp(t, "# Walk")
	tt := ui.NewTester(a.View, 900, 600)
	r, ok := tt.Find(outlineToggleLabel)
	if !ok {
		t.Fatal("missing outline toggle")
	}
	centerX, centerY := r.X+r.W/2, r.Y+r.H/2
	tickWidth := func() int {
		pixels := tt.Image()
		width := 0
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if pixels.RGBAAt(x, int(centerY)).R < 215 {
				width++
			}
		}
		return width
	}
	rest := tickWidth()
	tt.Move(centerX, centerY)
	tt.Advance(45 * time.Millisecond)
	mid := tickWidth()
	tt.Advance(150 * time.Millisecond)
	hovered := tickWidth()
	tt.Move(100, centerY)
	tt.Advance(150 * time.Millisecond)
	returned := tickWidth()
	if rest == 0 || rest >= mid || mid >= hovered || returned != rest || a.sidebarOpen {
		t.Fatalf("tick widths at rest, mid-hover, hover and after leaving: %d, %d, %d, %d (sidebar open=%t)", rest, mid, hovered, returned, a.sidebarOpen)
	}
}

func TestNoteSheetAnimatesAroundWindowControls(t *testing.T) {
	a := writingApp(t, "# Walk")
	tt := ui.NewTester(a.View, 900, 700)
	bar := ui.TitleBar{Left: 76, Height: 44, Bottom: 30}
	tt.SetTitleBar(bar)
	sheet, _ := tt.Find("Note sheet")
	back, _ := tt.Find("Back to library")
	button, _ := tt.Find(outlineToggleLabel)
	if back.X < bar.Left+6 || back.Y+back.H > button.Y {
		t.Fatalf("collapsed controls misplaced: back %+v, toggle %+v", back, button)
	}
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	tt.Advance(110 * time.Millisecond)
	moving, _ := tt.Find("Note sheet")
	split, ok := tt.Find("Outline sidebar")
	movingButton, _ := tt.Find(outlineToggleLabel)
	if moving.X <= sheet.X || moving.X >= 232 || moving.X+moving.W != 892 || !ok || split.W >= 232 {
		t.Fatalf("opening frame: sheet %+v, sidebar %+v", moving, split)
	}
	if movingButton.X-button.X != moving.X-sheet.X || movingButton.Y != button.Y {
		t.Fatalf("moving toggle %+v does not follow sheet %+v", movingButton, moving)
	}
	tt.Advance(130 * time.Millisecond)
	open, _ := tt.Find("Note sheet")
	back, _ = tt.Find("Back to library")
	if open.X != 232 || back.X != open.X+11 {
		t.Fatalf("open controls: sheet %+v, back %+v", open, back)
	}
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	tt.Advance(110 * time.Millisecond)
	moving, _ = tt.Find("Note sheet")
	if moving.X <= sheet.X || moving.X >= open.X {
		t.Fatalf("closing frame: %+v", moving)
	}
	tt.Advance(130 * time.Millisecond)
	if _, ok := tt.Find("Outline sidebar"); ok {
		t.Fatal("sidebar still built after closing")
	}
}

func TestNoteSheetRespectsTouchSafeArea(t *testing.T) {
	a, tt := writingTest(t, "# Walk")
	a.layout.touch = true
	tt.SetSize(480, 700)
	tt.SetInsets(24, 12, 40, 16)
	sheet, _ := tt.Find("Note sheet")
	if sheet != (ui.Rect{X: 24, Y: 32, W: 436, H: 620}) {
		t.Fatalf("sheet in safe area = %+v", sheet)
	}
}
