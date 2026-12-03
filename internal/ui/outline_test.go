package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOutlineIndexesRenderedHeadingsAndJumps(t *testing.T) {
	gap := strings.Repeat("Riverbank.\n\n", 36)
	a, tt := writingTest(t, "# Walk\n\n```md\n## Code sample\n```\n\n"+gap+"River **notes**\n------------\n\n### Bridge\n\n"+gap+"## Bridge\n\n"+gap)
	headings := a.page.headings
	if len(headings) != 4 || headings[1].title != "River notes" || headings[1].level != 2 || headings[2].title != "Bridge" || headings[3].title != "Bridge" || headings[2].line >= headings[3].line {
		t.Fatalf("unexpected outline: %+v", headings)
	}
	before, _ := tt.Find("Note body")
	selection := a.page.state.Selection()
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	panel, ok := tt.Find("Outline headings")
	body, _ := tt.Find("Note body")
	if !ok || body != before {
		t.Fatal("outline overlaps the desktop editor", panel, body)
	}
	if err := tt.Click("River notes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st := &a.page.state; st.ScrollY() != st.LineTop(headings[1].line) || st.Selection() != selection || a.page.outlineOpen {
		t.Fatalf("jump: scroll=%v want=%v selection=%+v open=%t", st.ScrollY(), st.LineTop(headings[1].line), st.Selection(), a.page.outlineOpen)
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
	if err := tt.Click("Document outline"); err != nil {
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
	marker, _ := tt.Find("Document outline")
	if marker.X < a.outlineEdge() || marker.W < 44 {
		t.Fatal("outline overlaps the back gesture or has a small target", marker)
	}
	tt.Move(marker.X+marker.W/2, marker.Y+8)
	if _, ok := tt.Find("Outline headings"); ok {
		t.Fatal("touch outline opened on hover")
	}
	tap("Document outline")
	tap("Dismiss outline")
	if a.page.outlineOpen || a.page.state.Focused() {
		t.Fatal("dismiss should restore reading")
	}
	tap("Document outline")
	tap("Next stop")
	if a.page.outlineOpen || a.page.state.Focused() || a.page.state.ScrollY() != a.page.state.LineTop(a.page.headings[1].line) {
		t.Fatal("touch jump did not return to the target in reading mode")
	}
}

func TestHoverOutlineLeavesPageInPlace(t *testing.T) {
	a, tt := writingTest(t, "# Walk\n\n## Bridge\n")
	tt.SetSize(900, 800)
	mark, ok := tt.Find("Document outline")
	if !ok {
		t.Fatal("missing markers")
	}
	back, ok := tt.Find("Back to library")
	if !ok || mark.Y+mark.H/2 != (800+2*back.Y+back.H)/2 {
		t.Fatalf("outline not centered between navigation and window bottom: mark=%+v back=%+v", mark, back)
	}
	body, _ := tt.Find("Note body")
	tt.Move(mark.X+mark.W/2, mark.Y+6)
	panel, ok := tt.Find("Outline headings")
	if !ok {
		t.Fatal("hover did not show headings")
	}
	expandedMark, _ := tt.Find("Document outline")
	if expandedMark != mark || panel.Y+panel.H/2 != mark.Y+mark.H/2 {
		t.Fatalf("opening outline moved its center: before=%+v after=%+v panel=%+v", mark, expandedMark, panel)
	}
	tt.Move(panel.X+10, panel.Y+12)
	if _, ok := tt.Find("Outline headings"); !ok {
		t.Fatal("cannot move into headings")
	}
	tt.Move(body.X+body.W-10, body.Y+200)
	after, _ := tt.Find("Note body")
	if _, ok := tt.Find("Outline headings"); ok || after != body || a.page.outlineOpen {
		t.Fatal("hover should close without reflow")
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
