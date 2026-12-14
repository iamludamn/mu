package store

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func browserFinalEdit(path, previous, text string) FinalEdit {
	start := 0
	for start < len(previous) && start < len(text) && previous[start] == text[start] {
		start++
	}
	for start > 0 && start < len(text) && !utf8.RuneStart(text[start]) {
		start--
	}
	a, b := len(previous), len(text)
	for a > start && b > start && previous[a-1] == text[b-1] {
		a--
		b--
	}
	for b < len(text) && !utf8.RuneStart(text[b]) {
		a++
		b++
	}
	return FinalEdit{
		Path: path, BaseHash: textHash(previous), ResultHash: textHash(text),
		Start: start, End: a, Insert: text[start:b],
	}
}

func TestBrowserFinalEdit(t *testing.T) {
	for _, tc := range [][2]string{
		{"", "你好"}, {"你好", ""}, {"x六", "x公"}, {"日①", "水①"},
		{"😀", "😃"}, {"标题\n中文", "标题\n英文"}, {"", ""}, {"ab", "acb"},
	} {
		edit := browserFinalEdit("example.md", tc[0], tc[1])
		if !utf8.ValidString(edit.Insert) {
			t.Fatalf("invalid inserted UTF-8 for %q", tc)
		}
		for _, incoming := range tc {
			got, err := edit.apply(incoming)
			if err != nil || got != tc[1] {
				t.Errorf("apply %q to %q: got %q, %v", tc, incoming, got, err)
			}
		}
		if _, err := edit.apply("edited elsewhere"); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale change to %q: %v", tc[0], err)
		}
	}
	base := strings.Repeat("汉字", 50000)
	if e := browserFinalEdit("large.md", base, base+"a"); e.Insert != "a" || e.Start != len(base) || e.End != len(base) {
		t.Fatal("an appended character should fit in a keepalive request")
	}
}
