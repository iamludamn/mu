package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

func TestOutlineIndexesRenderedHeadingsAndJumps(t *testing.T) {
	gap := strings.Repeat("Riverbank.\n\n", 36)
	a, tt := writingTest(t, "# Walk\n\n```md\n## Code sample\n```\n\n"+gap+"River **notes**\n------------\n\n### Bridge\n\n"+gap+"## Bridge\n\n"+gap)
	tt.SetSize(760, 800)
	headings := a.page.headings
	if len(headings) != 4 || headings[1].title != "River notes" || headings[1].level != 2 || headings[2].title != "Bridge" || headings[3].title != "Bridge" || headings[2].line >= headings[3].line {
		t.Fatalf("unexpected outline: %+v", headings)
	}
	before, _ := tt.Find("Note body")
	selection := a.page.state.Selection()
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	panel, ok := tt.Find("Outline headings")
	body, _ := tt.Find("Note body")
	if !ok || body != before || panel.X+panel.W <= body.X {
		t.Fatal("narrow outline should overlay the editor without moving it", panel, body)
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

func TestOutlineMarginaliaAcrossAppearances(t *testing.T) {
	for _, palette := range theme.Palettes {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%t", palette.Name, dark), func(t *testing.T) {
				prose := strings.Repeat("MMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMM\n\n", 30)
				a, tt := writingTest(t, "# Walk\n\n"+prose+"## Bridge")
				a.setAppearance(palette, dark)
				tt.SetSize(1200, 800)
				mark, _ := tt.Find("Document outline")
				body, _ := tt.Find("Note body")
				before := tt.Image()
				tt.Move(mark.X+mark.W/2, mark.Y+mark.H/2)
				panel, ok := tt.Find("Outline headings")
				if !ok || panel.X+panel.W > body.X {
					t.Fatalf("wide outline crosses the reading column: panel=%+v body=%+v", panel, body)
				}
				tt.Move(panel.X, mark.Y+mark.H/2)
				tt.Move(panel.X+12, panel.Y+12)
				if _, ok := tt.Find("Outline headings"); !ok {
					t.Fatal("outline collapsed between the rail and headings")
				}
				after := tt.Image()
				// The trailing edge sits over the original paper or margin wash.
				x := int(panel.X + panel.W - 1)
				for y := int(panel.Y); y < int(panel.Y+panel.H); y++ {
					if after.RGBAAt(x, y) != before.RGBAAt(x, y) {
						t.Fatalf("wide outline painted over the page at (%d, %d)", x, y)
					}
				}
				tt.Key(0, ui.KeyEscape)
				if _, ok := tt.Find("Outline headings"); ok {
					t.Fatal("Escape did not suppress outline hover")
				}

				tt.SetSize(760, 800)
				tt.Move(700, 400)
				body, _ = tt.Find("Note body")
				before = tt.Image()
				tt.Key(commandKey()|ui.Shift, ui.KeyO)
				panel, ok = tt.Find("Outline headings")
				after = tt.Image()
				if current, _ := tt.Find("Note body"); !ok || current != body {
					t.Fatal("narrow outline moved the reading column")
				}
				// Compare pixels well above the list where the scrim covers prose.
				// At its right edge it reveals the original pixels over 40 points.
				right := int(panel.X + panel.W)
				covered, feathered := false, false
				for y := int(body.Y) + 50; y < int(panel.Y)-10; y++ {
					page := after.RGBAAt(1, y)
					for x := int(body.X); x < right+48; x++ {
						base, open := before.RGBAAt(x, y), after.RGBAAt(x, y)
						switch {
						case x < right:
							if open != page {
								t.Fatalf("scrim differs from page background at (%d, %d)", x, y)
							}
							covered = covered || open != base
						case x < right+40:
							feathered = feathered || open != base && open != page
						case open != base:
							t.Fatalf("scrim painted past the fade at (%d, %d)", x, y)
						}
					}
				}
				if !covered || !feathered {
					t.Fatal("expected opaque scrim and a blended edge over the prose")
				}
				tt.ClickAt(body.X+body.W-10, body.Y+100)
				if _, ok := tt.Find("Outline headings"); ok {
					t.Fatal("clicking outside did not dismiss the outline")
				}
			})
		}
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
	if a.page.outlineOpen || a.page.state.ScrollY() != a.page.state.LineTop(a.page.headings[30].line) {
		t.Fatal("scrolled heading did not jump and dismiss")
	}
}
