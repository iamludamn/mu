package store

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
)

func workspace(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	must(t, err)
	t.Cleanup(func() { must(t, s.Close()) })
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, s *Store, name string) string {
	t.Helper()
	text, err := s.Read(name)
	must(t, err)
	return text
}

func TestSaveRetryKeepsOriginalFile(t *testing.T) {
	s := workspace(t)
	const path = "草稿.md"
	must(t, s.Create(path, "old"))
	stamp, err := s.Save(path, "old", "latest")
	must(t, err)
	before, err := s.entryInfo(path)
	must(t, err)
	s.SetChangeHooks(func(string, string) { t.Error("duplicate save notified observers") }, nil)
	// A page dismissal beacon can repeat the last autosave before the
	// editor has received its reply.
	got, err := s.Save(path, "old", "latest")
	must(t, err)
	after, err := s.entryInfo(path)
	must(t, err)
	if !os.SameFile(before, after) || !stamp.Equal(got) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("duplicate save replaced the file or changed its timestamp")
	}
	if _, err := s.Save(path, "old", "different"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}
}

func TestUntitledFilesAndFirstLineTitles(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("Drafts"))
	must(t, s.Create("Drafts/Untitled.md", "Keep"))
	other, err := Open(s.Dir())
	must(t, err)
	defer other.Close()
	type result struct {
		entry Entry
		err   error
	}
	results := make(chan result, 2)
	for _, client := range []*Store{s, other} {
		go func() {
			e, err := client.CreateUntitled("Drafts")
			results <- result{e, err}
		}()
	}
	names := map[string]bool{}
	for range 2 {
		r := <-results
		must(t, r.err)
		names[r.entry.Path] = true
		if r.entry.Modified.IsZero() || read(t, s, r.entry.Path) != NewNoteBody {
			t.Fatal(r.entry)
		}
	}
	if !names["Drafts/Untitled 2.md"] || !names["Drafts/Untitled 3.md"] || read(t, s, "Drafts/Untitled.md") != "Keep" {
		t.Fatal(names)
	}
	for _, dir := range []string{"", "../other", "Drafts/../Drafts", ".hidden", "/tmp"} {
		if _, err := s.CreateUntitled(dir); !errors.Is(err, ErrPath) {
			t.Fatalf("invalid directory %q: %v", dir, err)
		}
	}
	const name = "Drafts/Untitled 2.md"
	const source = "\r\n\r\n**River** notes\r\nReeds by the ferry.\r\n"
	_, err = s.Save(name, NewNoteBody, source)
	must(t, err)
	catalog, err := s.Scan(nil)
	must(t, err)
	e := catalog[name]
	if e.Title() != "River notes" || e.Excerpt != "Reeds by the ferry." || len(catalog.Search("River notes", ByModified)) != 2 || read(t, s, name) != source {
		t.Fatalf("title=%q excerpt=%q", e.Title(), e.Excerpt)
	}
	catalog.Update(name, "", e.Modified)
	if entry := catalog[name]; entry.Title() != "Untitled 2" || entry.Excerpt != "" {
		t.Fatal(entry)
	}
	must(t, s.Rename(name, "Drafts/Riverside.md"))
	catalog, err = s.Scan(catalog)
	must(t, err)
	if got := catalog["Drafts/Riverside.md"].Title(); got != "Riverside" {
		t.Fatal(got)
	}
}

func TestFileLifecycle(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("Drafts"))
	must(t, s.Create("Drafts/Rain.md", "First draft\r\n"))
	if err := s.Create("Drafts/Rain.md", "Overwrite"); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if got := read(t, s, "Drafts/Rain.md"); got != "First draft\r\n" {
		t.Fatal(got)
	}
	_, err := s.Save("Drafts/Rain.md", "First draft\r\n", "Final draft\r\n")
	must(t, err)
	must(t, s.Rename("Drafts/Rain.md", "Drafts/Rain at Night.MD"))
	must(t, s.Rename("Drafts", "Archive"))
	if got := read(t, s, "Archive/Rain at Night.MD"); got != "Final draft\r\n" {
		t.Fatal(got)
	}
	must(t, s.Create("Existing.md", "Keep"))
	if err := s.Rename("Archive/Rain at Night.MD", "Existing.md"); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	must(t, s.Delete("Archive/Rain at Night.MD"))
	must(t, s.Create("Archive/Another note.md", ""))
	must(t, s.Delete("Archive"))
	if _, err := s.Read("Archive/Another note.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if got := read(t, s, "Existing.md"); got != "Keep" {
		t.Fatal(got)
	}
}

func TestLegacyUntitledFilesKeepTheirDisplayTitles(t *testing.T) {
	const stem = "\u672a\u547d\u540d\u7b14\u8bb0"
	const body = "# Morning ferry\r\n\r\nFirst crossing of the day.\r\n"
	s := workspace(t)
	for _, name := range []string{stem, stem + " 2", stem + " 02"} {
		must(t, s.Create(name+".md", body))
	}
	catalog, err := s.Scan(nil)
	must(t, err)
	for _, name := range []string{stem, stem + " 2"} {
		if got := catalog[name+".md"].Title(); got != "Morning ferry" {
			t.Errorf("display title for %q: %q", name, got)
		}
		if read(t, s, name+".md") != body {
			t.Errorf("indexing changed %q", name)
		}
	}
	if got := catalog[stem+" 02.md"].Title(); got != stem+" 02" {
		t.Errorf("explicit filename lost its title: %q", got)
	}
}

func TestSearchAndSort(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("field"))
	must(t, s.Create("field/Rain.md", "Storm\nEaves"))
	must(t, s.Create("a.md", "Old news"))
	must(t, s.Create("b.MD", "New entry"))
	must(t, os.WriteFile(filepath.Join(s.Dir(), "ignore.txt"), []byte("storm"), 0o644))
	start := time.Unix(1_700_000_000, 0)
	for i, name := range []string{"field/Rain.md", "a.md", "b.MD"} {
		stamp := start.Add(time.Duration(i) * time.Hour)
		must(t, os.Chtimes(filepath.Join(s.Dir(), name), stamp, stamp))
	}
	catalog, err := s.Scan(nil)
	must(t, err)
	names := func(q string, order Order) []string {
		var got []string
		for _, e := range catalog.Search(q, order) {
			got = append(got, e.Path)
		}
		return got
	}
	for _, q := range []string{"Rain", " STorM ", "Eaves", "FIELd"} {
		if got := names(q, ByName); !slices.Equal(got, []string{"field", "field/Rain.md"}) {
			t.Errorf("%q: %v", q, got)
		}
	}
	if got := names("", ByModified); !slices.Equal(got, []string{"field", "b.MD", "a.md", "field/Rain.md"}) {
		t.Fatal(got)
	}
	if got := names("", ByName); !slices.Equal(got, []string{"field", "a.md", "b.MD", "field/Rain.md"}) {
		t.Fatal(got)
	}
	if got := names("ignore", ByName); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestRejectUnsafePaths(t *testing.T) {
	s := workspace(t)
	must(t, s.Create("keep.md", "inside"))
	outside := t.TempDir()
	secret := filepath.Join(outside, "keep.md")
	must(t, os.WriteFile(secret, []byte("outside"), 0o600))
	names := []string{"", ".", "..", "/absolute.md", "../keep.md", "a/../keep.md", "a//b.md", "C:/keep.md", `..\keep.md`, "a\x00.md"}
	if err := os.Symlink(outside, filepath.Join(s.Dir(), "link")); err == nil {
		must(t, os.Symlink(secret, filepath.Join(s.Dir(), "linked.md")))
		names = append(names, "link", "link/keep.md", "linked.md")
		index, err := s.Scan(nil)
		must(t, err)
		if len(index) != 1 {
			t.Fatal(index)
		}
	}
	for _, name := range names {
		_, readErr := s.Read(name)
		_, saveErr := s.Save(name, "", "changed")
		for _, err := range []error{readErr, saveErr, s.Create(name, ""), s.Mkdir(name), s.Delete(name), s.Rename("keep.md", name), s.Rename(name, "to.md")} {
			if !errors.Is(err, ErrPath) {
				t.Fatalf("path %q: %v", name, err)
			}
		}
	}
	if b, err := os.ReadFile(secret); err != nil || string(b) != "outside" {
		t.Fatal(string(b), err)
	}
	must(t, os.WriteFile(filepath.Join(s.Dir(), "other.txt"), []byte("hello"), 0o644))
	if !errors.Is(s.Delete("other.txt"), ErrNote) || !errors.Is(s.Rename("keep.md", "other.txt"), ErrNote) || !errors.Is(s.Create("other.txt", ""), ErrNote) {
		t.Fatal("non-Markdown file accepted")
	}
}

func TestSeedOnlyOnFirstUseOfEmptyDirectory(t *testing.T) {
	state := t.TempDir()
	prepare := func(s *Store) {
		t.Helper()
		_, err := s.Prepare(state, true)
		must(t, err)
	}
	s := workspace(t)
	prepare(s)
	first, err := s.Scan(nil)
	must(t, err)
	count := 0
	for _, e := range first {
		if !e.Dir {
			count++
		}
	}
	if count != 2 {
		t.Fatal(first)
	}
	prepare(s)
	next, err := s.Scan(nil)
	must(t, err)
	if !reflect.DeepEqual(first, next) {
		t.Fatal("reseeded workspace")
	}
	for _, e := range first {
		if filepath.Dir(e.Path) == "." {
			must(t, s.Delete(e.Path))
		}
	}
	prepare(s)
	empty, err := os.ReadDir(s.Dir())
	must(t, err)
	if len(empty) != 0 {
		t.Fatal(empty)
	}
	used := workspace(t)
	must(t, os.WriteFile(filepath.Join(used.Dir(), "unrelated.txt"), nil, 0o644))
	prepare(used)
	entries, err := os.ReadDir(used.Dir())
	must(t, err)
	if len(entries) != 1 {
		t.Fatal(entries)
	}

	configured := workspace(t)
	_, err = configured.Prepare(state, false)
	must(t, err)
	prepare(configured)
	entries, err = os.ReadDir(configured.Dir())
	must(t, err)
	if len(entries) != 0 {
		t.Fatal("seeded examples in a configured cloud workspace", entries)
	}
}

func TestDebounceAndFlush(t *testing.T) {
	s := workspace(t)
	must(t, s.Create("a.md", "one"))
	synctest.Test(t, func(t *testing.T) {
		var saved atomic.Int32
		d := s.Draft("a.md", "one", func() { saved.Add(1) })
		d.Edit("two")
		time.Sleep(400 * time.Millisecond)
		d.Edit("three")
		time.Sleep(499 * time.Millisecond)
		synctest.Wait()
		if got := read(t, s, "a.md"); got != "one" || !d.State().Dirty || saved.Load() != 0 {
			t.Fatal(got, d.State(), saved.Load())
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if got := read(t, s, "a.md"); got != "three" || d.State().Dirty || saved.Load() != 1 {
			t.Fatal(got, d.State(), saved.Load())
		}
		d.Edit("four")
		must(t, d.Flush())
		must(t, s.Rename("a.md", "b.md"))
		time.Sleep(time.Second)
		synctest.Wait()
		if got := read(t, s, "b.md"); got != "four" || saved.Load() != 1 {
			t.Fatal(got, saved.Load())
		}
		if _, err := s.Read("a.md"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	})
}

func TestFailedSavePreservesBothVersions(t *testing.T) {
	s := workspace(t)
	must(t, s.Create("a.md", "original"))
	d := s.Draft("a.md", "original", nil)
	must(t, os.WriteFile(filepath.Join(s.Dir(), "a.md"), []byte("external"), 0o644))
	d.Edit("mine")
	if err := d.Flush(); !errors.Is(err, ErrConflict) || !d.State().Dirty {
		t.Fatal(err, d.State())
	}
	if got := read(t, s, "a.md"); got != "external" {
		t.Fatal(got)
	}
	must(t, os.WriteFile(filepath.Join(s.Dir(), "a.md"), []byte("original"), 0o644))
	must(t, d.Flush())
	if got := read(t, s, "a.md"); got != "mine" || d.State().Dirty {
		t.Fatal(got, d.State())
	}
}

func TestWorkspaceMetadataStaysOutsideTheTree(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("journal"))
	must(t, s.Create("journal/keep.md", "visible"))
	for _, name := range []string{".git/refs.md", "journal/.obsidian/layout.md", "journal/.draft.md"} {
		p := filepath.Join(s.Dir(), name)
		must(t, os.MkdirAll(filepath.Dir(p), 0o700))
		must(t, os.WriteFile(p, []byte("private"), 0o600))
		if _, err := s.Read(name); !errors.Is(err, ErrPath) {
			t.Fatal(name, err)
		}
		if err := s.Delete(name); !errors.Is(err, ErrPath) {
			t.Fatal(name, err)
		}
	}
	c, err := s.Scan(nil)
	must(t, err)
	if len(c) != 2 || len(c.Search("private", ByName)) != 0 {
		t.Fatal(c)
	}
	if s.Delete("journal") == nil || read(t, s, "journal/keep.md") != "visible" {
		t.Fatal("a protected folder was partially removed")
	}
}

func TestSessionFilesAreSeparateAndAtomic(t *testing.T) {
	config := t.TempDir()
	a, err := workspace(t).Prepare(config, true)
	must(t, err)
	b, err := workspace(t).Prepare(config, true)
	must(t, err)
	settings := Session{Pinned: []string{"Work", "Work/Plan.md"}, Current: "Journal.md", SidebarOpen: true, Order: ByModified}
	must(t, a.Save(settings))
	got, err := a.Load()
	must(t, err)
	if !got.Equal(settings) {
		t.Fatal(got)
	}
	got, err = b.Load()
	must(t, err)
	if !got.Equal(Session{}) {
		t.Fatal("preferences leaked to another workspace", got)
	}
	must(t, os.WriteFile(a.path, []byte(`{"current":"Journal.md","mode":"split","dark":true,"appearance":"dark","list":true,"palette":"Slate","classic":true}`), 0o600))
	legacy, err := a.Load()
	must(t, err)
	if !legacy.Equal(Session{Current: "Journal.md"}) {
		t.Fatal("old workspace session lost", legacy)
	}
	must(t, os.WriteFile(a.path, []byte("{broken"), 0o600))
	if got, err := a.Load(); err == nil || !got.Equal(Session{}) {
		t.Fatal(got, err)
	}
	must(t, a.Save(settings))
	got, err = a.Load()
	must(t, err)
	if !got.Equal(settings) {
		t.Fatal(got)
	}
}

func TestPortableSessionSurvivesContainerRelocation(t *testing.T) {
	root := t.TempDir()
	original, moved := filepath.Join(root, "container-A"), filepath.Join(root, "container-B")
	s, err := Open(filepath.Join(original, "Documents", "notes"))
	must(t, err)
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(original, alias); err != nil {
		t.Skip(err)
	}
	state, err := s.prepare(filepath.Join(alias, "Library", "Mu"), true, true)
	must(t, err)
	must(t, state.Save(Session{SidebarOpen: true}))
	must(t, s.Delete("Methods"))
	must(t, s.Delete("Rain on Three Roofs.md"))
	must(t, s.Close())
	must(t, os.Rename(original, moved))
	s, err = Open(filepath.Join(moved, "Documents", "notes"))
	must(t, err)
	defer s.Close()
	state, err = s.prepare(filepath.Join(moved, "Library", "Mu"), true, true)
	must(t, err)
	got, err := state.Load()
	must(t, err)
	c, err := s.Scan(nil)
	must(t, err)
	if !got.SidebarOpen || len(c) != 0 {
		t.Fatal(got, c)
	}
}

func TestDeleteWhileAutosaveIsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := workspace(t)
		must(t, s.Mkdir("journal"))
		name := "journal/a.md"
		must(t, s.Create(name, "original"))
		d := s.Draft(name, "original", nil)
		d.Edit("pending")
		if err := d.Delete("another"); !errors.Is(err, ErrPath) || !d.State().Dirty {
			t.Fatal(err, d.State())
		}
		must(t, d.Delete("journal"))
		must(t, s.Mkdir("journal"))
		must(t, s.Create(name, "original"))
		time.Sleep(time.Second)
		synctest.Wait()
		if read(t, s, name) != "original" || d.State().Dirty {
			t.Fatal("a cancelled timer wrote to the new note")
		}
	})
}

func TestConflictCanBeSavedAsNewNote(t *testing.T) {
	s := workspace(t)
	must(t, s.Create("a.md", "initial"))
	d := s.Draft("a.md", "initial", nil)
	must(t, os.WriteFile(filepath.Join(s.Dir(), "a.md"), []byte("external"), 0o644))
	d.Edit("draft")
	if err := d.Flush(); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	d.Edit("initial")
	if !d.State().Dirty {
		t.Fatal("disk differs even after undo")
	}
	if err := d.SaveAs("a.md"); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	must(t, d.SaveAs("copy.md"))
	d.Edit("recovered")
	must(t, d.Flush())
	if read(t, s, "a.md") != "external" || read(t, s, "copy.md") != "recovered" {
		t.Fatal("wrong file after saving a copy")
	}
}

func TestLibraryExcerptsAndFullTextSearch(t *testing.T) {
	files := workspace(t)
	raw := "# Riverbank\n\nThe **stone** is still warm. See the [notes](notes.md).\n\n> Return tomorrow.\n\n" + strings.Repeat("\u6c34", 1000) + "NeedleFarFromPreview"
	must(t, files.Create("Riverbank.md", raw))
	c, err := files.Scan(nil)
	must(t, err)
	e := c["Riverbank.md"]
	if e.Title() != "Riverbank" || !strings.HasPrefix(e.Excerpt, "The stone is still warm. See the notes.\n\nReturn tomorrow.") || strings.Contains(e.Excerpt, "Needle") || !utf8.ValidString(e.Excerpt) {
		t.Fatalf("incorrect preview %q", e.Excerpt)
	}
	if got := c.Search("needlefar", ByName); len(got) != 1 || got[0].Path != e.Path {
		t.Fatal("search missed full note")
	}
	c.Update(e.Path, "# Revised\n\nRead `TakeOne`.", e.Modified)
	if c[e.Path].Excerpt != "Revised\n\nRead TakeOne." {
		t.Fatal(c[e.Path].Excerpt)
	}
}

func TestImageAttachmentsStayInWorkspace(t *testing.T) {
	f := workspace(t)
	must(t, os.WriteFile(filepath.Join(f.Dir(), "image.png"), []byte("image data"), 0600))
	must(t, os.Symlink(filepath.Join(f.Dir(), "image.png"), filepath.Join(f.Dir(), "alias.png")))
	b, err := f.ReadImage("image.png")
	must(t, err)
	if string(b) != "image data" {
		t.Fatal(string(b))
	}
	for _, name := range []string{"../image.png", "/image.png", ".private/a.png", "alias.png", "A.md"} {
		if _, err = f.ReadImage(name); err == nil {
			t.Fatalf("unexpected image access %s", name)
		}
	}
	c, err := f.Scan(nil)
	must(t, err)
	if len(c) != 0 {
		t.Fatal(c)
	}
}

func TestSavePastedImagesBesideNestedNote(t *testing.T) {
	f := workspace(t)
	must(t, f.Mkdir("Notes"))
	must(t, f.Create("Notes/A.md", ""))
	png := PastedImage{Data: []byte("test image"), Format: "png"}
	refs, err := f.SavePastedImages("Notes/A.md", []PastedImage{png})
	must(t, err)
	if len(refs) != 1 || path.Dir(refs[0]) != "assets" {
		t.Fatalf("image refs = %v", refs)
	}
	saved, err := f.ReadImage("Notes/" + refs[0])
	must(t, err)
	if string(saved) != string(png.Data) {
		t.Fatalf("saved image = %q", saved)
	}
	if _, err := f.SavePastedImages("Notes/A.md", []PastedImage{png, {Format: "unsupported"}}); err == nil {
		t.Fatal("expected the paste to fail")
	}
	entries, err := os.ReadDir(filepath.Join(f.Dir(), "Notes", "assets"))
	must(t, err)
	if len(entries) != 1 || entries[0].Name() != path.Base(refs[0]) {
		t.Fatalf("failed paste left extra attachments: %v", entries)
	}
}

func TestPreviewKeepsMarkdownAfterTitle(t *testing.T) {
	for _, name := range []string{"Walk.md", "Untitled.md"} {
		e := Entry{Path: name}
		body := "## Field notes\n\n> North shore\n\n![Map](media/map.png)"
		e.index("# Walk\n\n" + body)
		if e.Title() != "Walk" || e.Preview != body {
			t.Fatalf("%s: title %q, preview %q", name, e.Title(), e.Preview)
		}
		e.index("# Walk")
		if e.Preview != "" {
			t.Fatalf("%s repeated its title in the preview", name)
		}
	}
}

func TestRenameUntitled(t *testing.T) {
	for _, tc := range []struct{ old, title, existing, want string }{
		{"Untitled.md", "河岸日志", "", "河岸日志.md"},
		{"Drafts/Untitled 2.md", "River notes", "Drafts/River notes.md", "Drafts/River notes 2.md"},
		{"未命名笔记.md", " .A/\\:*?\"<>|\x01B.. ", "", "AB.md"},
		{"Untitled.md", " .. ", "", "Untitled.md"},
		{"Untitled.md", "", "", "Untitled.md"},
		{"Untitled.md", "CoN.txt", "", "Untitled.md"},
		{"Untitled.md", "LPT9", "", "Untitled.md"},
		{"Untitled.md", "COM1", "", "Untitled.md"},
		{"Named.md", "Changed", "", "Named.md"},
		{"Untitled.md", strings.Repeat("河", 60), "", strings.Repeat("河", 40) + ".md"},
		{"Untitled.md", strings.Repeat("a", 100), "", strings.Repeat("a", 80) + ".md"},
	} {
		t.Run(tc.old+"/"+tc.title, func(t *testing.T) {
			s := workspace(t)
			must(t, s.Mkdir("Drafts"))
			must(t, s.Create(tc.old, "draft"))
			if tc.existing != "" {
				must(t, s.Create(tc.existing, "existing"))
			}
			got, err := s.RenameUntitled(tc.old, tc.title)
			must(t, err)
			if got != tc.want || read(t, s, got) != "draft" {
				t.Fatalf("renamed to %q, want %q", got, tc.want)
			}
			if tc.existing != "" && read(t, s, tc.existing) != "existing" {
				t.Fatal("overwrote existing note")
			}
			if got != tc.old {
				if _, err := s.Read(tc.old); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("old path: %v", err)
				}
			}
		})
	}
	if got := FirstHeadingTitle("# **河岸**   [日志](https://example.com)\n## Body"); got != "河岸 日志" {
		t.Fatalf("plain heading: %q", got)
	}
	for _, body := range []string{"# ", "# ###", "## Other", "\n# Later", "Setext\n======", "> # Quote"} {
		if got := FirstHeadingTitle(body); got != "" {
			t.Fatalf("title for %q: %q", body, got)
		}
	}
}
