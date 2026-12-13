package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

func TestBlankRowCaretHeight(t *testing.T) {
	const table = "| A | B |\n| --- | --- |\n| 1 | 2 |"
	const code = "```go\nvalue\n```"
	blocks := []string{"Paragraph", "- Item", "---", code, table}
	for level := 1; level <= 6; level++ {
		blocks = append(blocks, strings.Repeat("#", level)+" Heading")
	}
	for _, block := range blocks {
		t.Run(strings.SplitN(block, "\n", 2)[0], func(t *testing.T) {
			const body = "First\n\n"
			a, tt := writingTest(t, body+block+"\n\nLast")
			st := &a.page.state
			for _, offset := range []int{len(body) - 1, len(body) + len(block) + 1} {
				for _, at := range []int{0, offset} {
					st.Select(at, at)
					tt.Frame()
					if got := caretRect(t, st, offset).H; got != theme.BodySize*theme.Leading {
						t.Errorf("blank row at %d with selection at %d: height=%v", offset, at, got)
					}
				}
			}
		})
	}
}

func TestBlankRowTypingKeepsFollowingRowsFixed(t *testing.T) {
	const table = "| A | B |\n| --- | --- |\n| 1 | 2 |"
	const code = "```go\nvalue\n```"
	for _, tc := range []struct {
		name, before, after, anchor string
		enter                       bool
	}{
		{"heading and rule", "### Persona 7", "\n\n---\n\n## 双仓架构", "---", true},
		{"heading and heading", "### First\n", "\n## Second", "Second", false},
		{"paragraphs", "First\n", "\nLast", "Last", false},
		{"list items", "- First\n", "\n- Last", "- Last", false},
		{"before rule", "First\n", "\n* * *\n\nLast", "Last", false},
		{"before code", "First\n", "\n" + code + "\n\nLast", "Last", false},
		{"after code", code + "\n", "\nLast", "Last", false},
		{"before table", "First\n", "\n" + table + "\n\nLast", "Last", false},
		{"after table", table + "\n", "\nLast", "Last", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := writingTest(t, tc.before+tc.after)
			p := a.page
			p.state.Select(len(tc.before), len(tc.before))
			tt.Frame()
			if tc.enter {
				tt.Key(0, ui.KeyEnter)
			}
			blank := a.text
			rowY := func(anchor string) float32 {
				at := strings.Index(p.state.Buffer.Snapshot().String(), anchor)
				return caretRect(t, &p.state, at).Y
			}
			anchors := []string{tc.anchor}
			if tc.enter {
				anchors = append(anchors, "双仓架构")
			}
			wantY := make([]float32, len(anchors))
			for i, anchor := range anchors {
				wantY[i] = rowY(anchor)
			}
			check := func(stage string) {
				t.Helper()
				tt.Frame()
				for i, anchor := range anchors {
					if got := rowY(anchor); got != wantY[i] {
						t.Errorf("%s: %q Y=%v, want %v", stage, anchor, got, wantY[i])
					}
				}
			}
			at := p.state.Selection().Head
			withText := func(text string) string { return blank[:at] + text + blank[at:] }
			tt.Type("x")
			if a.text != withText("x") {
				t.Fatalf("typing produced %q", a.text)
			}
			check("typed")
			tt.Key(0, ui.KeyBackspace)
			check("deleted typing")
			p.inputMethod.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
			check("IME preedit")
			if got := p.state.Buffer.Snapshot().String(); got != withText("ni") {
				t.Fatalf("IME preedit produced %q", got)
			}
			p.inputMethod.ReplaceText(nil, "你")
			check("IME commit")
			if a.text != withText("你") {
				t.Fatalf("IME commit produced %q", a.text)
			}
			tt.Key(0, ui.KeyBackspace)
			check("deleted commit")
			if a.text != blank {
				t.Errorf("round trip left %q, want %q", a.text, blank)
			}
		})
	}
}

func TestFenceAndBlankRowNavigationKeepsLayoutFixed(t *testing.T) {
	const raw = "Start\n\n```go\nvalue\n```\n\nLast"
	a, tt := writingTest(t, raw)
	st := &a.page.state
	st.Select(0, 0)
	tt.Frame()
	want := caretRect(t, st, strings.Index(raw, "Last")).Y
	check := func(line int) {
		t.Helper()
		doc := st.Buffer.Snapshot()
		head := st.Selection().Head
		if got := doc.LineOf(head); got != line {
			t.Fatalf("caret on row %d, want %d", got, line)
		}
		height := float32(theme.BodySize * theme.Leading)
		if line >= 2 && line <= 4 {
			height = theme.CodeSize * theme.CodeLeading
		}
		if got := caretRect(t, st, head).H; got != height {
			t.Errorf("row %d: height=%v, want %v", line, got, height)
		}
		if got := caretRect(t, st, strings.Index(raw, "Last")).Y; got != want {
			t.Errorf("row %d: following paragraph Y=%v, want %v", line, got, want)
		}
	}
	for line := 1; line <= 6; line++ {
		tt.Key(0, ui.KeyDown)
		check(line)
	}
	for line := 5; line >= 0; line-- {
		tt.Key(0, ui.KeyUp)
		check(line)
	}
}

func TestSelectionKeepsInteriorBlocksLaidOut(t *testing.T) {
	src := "Before\n\n## 标题\n\n- [ ] Task\n\n> 引用\n\n| Header | Value |\n| --- | --- |\n| Example | 结果 |\n\n" +
		"```go\nvar x = 1\n```\n\n---\n\n[Label](https://example.org/" +
		strings.Repeat("a", 96) + ")\n\nAfter"
	a, tt := writingTest(t, src)
	st := &a.page.state
	st.Select(0, 0)
	tt.Frame()
	last := st.Buffer.Pos(len(src)).Line
	y := make([]float64, last+1)
	for i := range y {
		y[i] = st.LineTop(i)
	}
	st.Select(0, len(src))
	tt.Frame()
	for i, want := range y {
		if got := st.LineTop(i); got != want {
			t.Errorf("selected line %d moved by %.1f", i, got-want)
		}
	}
}

func TestInputNearVisibleEdgeKeepsScroll(t *testing.T) {
	src := strings.Repeat("Text near viewport edge\n", 120)
	a, tt := writingTest(t, src)
	st := &a.page.state
	at := strings.Index(src, "near") + len(src)/2
	st.Select(at, at)
	tt.Frame()
	st.SetScrollY(st.LineTop(st.Buffer.Pos(at).Line) - 12)
	tt.Frame()
	before := st.ScrollY()
	tt.Type("x")
	tt.Frame()
	if got := st.ScrollY(); got != before {
		t.Fatalf("typing on visible row moved scroll by %.1f", got-before)
	}
}

func TestInlineCodeEditingKeepsFollowingTextFixed(t *testing.T) {
	const src = "前文 `inline` 后文"
	a, tt := writingTest(t, src)
	st := &a.page.state
	after := strings.Index(src, "后文")
	st.Select(after, after)
	tt.Frame()
	want := caretRect(t, st, after)
	at := strings.Index(src, "inline") + 2
	st.Select(at, at)
	tt.Frame()
	if got := caretRect(t, st, after); got != want {
		t.Fatalf("entering code moved adjacent text from %+v to %+v", want, got)
	}
}
