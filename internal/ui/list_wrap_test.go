package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestListSoftWrapHangingIndent(t *testing.T) {
	for _, prefix := range []string{
		"1. ", "- ", "* ", "+ ", "- [ ] ", "- [x] ",
		"- Parent\n  - ", "- Parent\n  - Child\n    1. ",
		"- Parent\n  - Child\n    - Grandchild\n      - [x] ",
		"> - ", "> > - ",
	} {
		t.Run(prefix, func(t *testing.T) {
			body := prefix + strings.Repeat("中英混排 distro business and more words 包名精确版本 ", 15) + "\n\nEnd"
			a, tt := writingTest(t, body)
			tt.SetSize(440, 650)
			st := &a.page.state
			st.Select(len(body), len(body))
			tt.Frame()
			checkListWrap(t, st, body, len(prefix))
			if strings.Contains(prefix, "[") {
				st.Select(len(prefix), len(prefix))
				tt.Frame()
				label := "Mark complete"
				if strings.Contains(prefix, "[x]") {
					label = "Mark incomplete"
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				if got := st.Buffer.String(); got == body {
					t.Fatal("checkbox click did not edit the task")
				}
				checkListWrap(t, st, st.Buffer.String(), len(prefix))
			} else {
				marker := len(strings.TrimRight(prefix, " ")) - 1
				st.Select(marker, marker)
				tt.Frame()
				checkListWrap(t, st, body, len(prefix))
			}
		})
	}
}

func checkListWrap(t *testing.T, st *editor.State, body string, start int) {
	t.Helper()
	first := caretRect(t, st, start)
	y, rows := first.Y, 1
	line, _, _ := strings.Cut(body[start:], "\n")
	for i := range line {
		r := caretRect(t, st, start+i)
		if r.Y <= y {
			continue
		}
		y = r.Y
		rows++
		if math.Abs(float64(r.X-first.X)) >= 1 {
			t.Errorf("row %d starts at %.2f, want %.2f", rows, r.X, first.X)
		}
		if rows == 3 {
			return
		}
	}
	t.Fatalf("got %d visual rows, want at least 3", rows)
}

func TestWrappedListDecorationGeometry(t *testing.T) {
	const code = "distro.business.json"
	const strike = "ossShell.tag"
	const underline = "包名@精确版本"
	body := "- Parent\n  1. " + strings.Repeat("构建期通过 distro.*.json 注入，混排说明。 ", 5) +
		"`" + code + "` and ~~" + strike + "~~ plus <u>" + underline + "</u> continued.\n"
	a, tt := writingTest(t, body)
	tt.SetSize(540, 600)
	p, st := a.page, &a.page.state
	start := strings.Index(body, code)
	st.Select(start+2, start+2)
	tt.Frame()

	assertRange := func(start, end int) {
		t.Helper()
		from, to := caretRect(t, st, start), caretRect(t, st, end)
		first := caretRect(t, st, strings.Index(body, "  1."))
		if from.Y <= first.Y || from.Y != to.Y {
			t.Fatalf("%q must fit on a continuation row: %+v to %+v", body[start:end], from, to)
		}
		rects := p.inputMethod.lineSelectionRects(1, start, end)
		if len(rects) != 1 {
			t.Fatalf("%q has %d rects, want 1", body[start:end], len(rects))
		}
		want := ui.Rect{X: from.X - readingColumnLeft, Y: from.Y - first.Y, W: to.X - from.X, H: from.H}
		got := rects[0]
		for _, d := range []float32{got.X - want.X, got.Y - want.Y, got.W - want.W, got.H - want.H} {
			if math.Abs(float64(d)) >= 1 {
				t.Fatalf("%q rect = %+v, want %+v", body[start:end], got, want)
			}
		}
	}

	if len(p.decoration.codeBackgrounds) != 1 || len(p.decoration.marks) != 2 {
		t.Fatalf("got backgrounds %+v and marks %+v", p.decoration.codeBackgrounds, p.decoration.marks)
	}
	for _, code := range p.decoration.codeBackgrounds {
		assertRange(code.start, code.end)
	}
	for _, mark := range p.decoration.marks {
		assertRange(mark.start, mark.end)
	}

	// AppKit's hit-test path must also find the text on its wrapped row.
	at := start + len("distro.")
	caret := caretRect(t, st, at)
	i, ok := p.inputMethod.IndexForPoint(ui.Point{X: caret.X, Y: caret.Y + caret.H/2})
	if want := ui.UTF16Len(body[:at]); !ok || i != want {
		t.Fatalf("hit index = %d (%v), want %d", i, ok, want)
	}
}

func TestListHardContinuationSoftWrap(t *testing.T) {
	const prefix = "- Body\n  "
	body := prefix + strings.Repeat("中英混排 distro business and more words 包名精确版本 ", 15)
	a, tt := writingTest(t, body)
	tt.SetSize(440, 650)
	st := &a.page.state
	st.Select(len(prefix), len(prefix))
	tt.Frame()
	first, continuation := caretRect(t, st, len("- ")), caretRect(t, st, len(prefix))
	if math.Abs(float64(first.X-continuation.X)) >= 1 {
		t.Fatalf("continuation starts at %g, want %g", continuation.X, first.X)
	}
	checkListWrap(t, st, body, len(prefix))
}

func TestListMarkedTextSpansNativeRows(t *testing.T) {
	const prefix = "- [ ] Listen "
	a, tt := writingTest(t, prefix)
	tt.SetSize(440, 550)
	p, st := a.page, &a.page.state
	st.Select(len(prefix), len(prefix))
	tt.Frame()
	mark := strings.Repeat("中英 woxiangbaocun ", 12)
	tt.Compose(mark, len(mark))
	if p.inputMethod.marked == nil {
		t.Fatal("missing marked text")
	}
	start, end := p.inputMethod.bytes(*p.inputMethod.marked)
	rects := p.inputMethod.lineSelectionRects(0, start, end)
	if len(rects) < 3 {
		t.Fatalf("marked text spans %d rows, want at least 3", len(rects))
	}
	first := caretRect(t, st, 0)
	want := caretRect(t, st, start)
	remaining := rects
	for i := range mark {
		caret := caretRect(t, st, start+i)
		if caret.Y < want.Y || caret.Y == want.Y && i != 0 {
			continue
		}
		if len(remaining) == 0 {
			t.Fatalf("missing rect at wrapped caret %+v", caret)
		}
		want = caret
		got := remaining[0]
		if math.Abs(float64(got.X+readingColumnLeft-want.X)) >= 1 || math.Abs(float64(got.Y+first.Y-want.Y)) >= 1 {
			t.Fatalf("rect %+v does not start at caret %+v", got, want)
		}
		remaining = remaining[1:]
	}
	if len(remaining) != 0 {
		t.Fatalf("%d remaining marked-text rects", len(remaining))
	}
}
