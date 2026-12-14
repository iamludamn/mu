package store

import (
	"errors"
	"testing"
)

func TestFolderDepthPreservesLegacyNotes(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("Plans"))
	must(t, s.Mkdir("Inbox"))
	must(t, s.Create("Plans/A.md", "A"))
	must(t, s.Rename("Plans/A.md", "Inbox/A.md"))
	_, err := s.CreateUntitled("Plans")
	must(t, err)

	const legacy = "Plans/2020/Old.md"
	body := "original"
	must(t, s.ApplyNote(legacy, nil, &body))
	_, err = s.CreateUntitled("Plans/2020")
	for op, e := range map[string]error{
		"new folder":  s.Mkdir("Plans/Extra"),
		"new note":    s.Create("Plans/2020/New.md", "B"),
		"untitled":    err,
		"move folder": s.Rename("Inbox", "Plans/Inbox"),
		"move note":   s.Rename("Inbox/A.md", "Plans/2020/A.md"),
	} {
		if !errors.Is(e, ErrFolderDepth) {
			t.Errorf("%s: %v", op, e)
		}
	}
	for name, want := range map[string]string{legacy: body, "Inbox/A.md": "A"} {
		if got, err := s.Read(name); err != nil || got != want {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	_, err = s.Save(legacy, body, "edit")
	must(t, err)
	must(t, s.Rename(legacy, "Plans/2020/Updated.md"))
	must(t, s.Rename("Plans/2020/Updated.md", "Plans/Updated.md"))
	must(t, s.Rename("Plans/2020", "Archive"))
	if got, err := s.Read("Plans/Updated.md"); err != nil || got != "edit" {
		t.Fatal(got, err)
	}
}
