package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTypedSpaceMovesCaret(t *testing.T) {
	for _, source := range []string{
		"|", "河岸|", "> 河岸|",
		"# 渡口|", "# |渡口", "# 渡口 ##|", "# |",
		"- |", "1. |", "- [ ] |", "- [x] |", "- 河岸|",
		"- 河岸\n  |", "- 上游\n  - 河岸\n    |",
	} {
		t.Run(source, func(t *testing.T) {
			before, after, _ := strings.Cut(source, "|")
			a, tt := writingTest(t, before+after)
			state := &a.page.state
			state.Select(len(before), len(before))
			tt.Frame()
			for range 3 {
				prev, _ := state.Rect(state.Cursor())
				tt.TypeKey(0, ui.KeySpace, " ")
				before += " "
				if got := state.Buffer.String(); got != before+after || state.Cursor() != len(before) {
					t.Fatalf("source %q, caret %d; want %q at %d", got, state.Cursor(), before+after, len(before))
				}
				next, _ := state.Rect(state.Cursor())
				if next.X <= prev.X {
					t.Errorf("space at byte %d: caret x %.1f → %.1f", len(before), prev.X, next.X)
				}
			}
		})
	}
}
