package store

import (
	"errors"
	"io/fs"
	"os"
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

func TestUntitledFilesAndFirstLineTitles(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("手稿"))
	must(t, s.Create("手稿/未命名笔记.md", "保留"))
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
			e, err := client.CreateUntitled("手稿")
			results <- result{e, err}
		}()
	}
	names := map[string]bool{}
	for range 2 {
		r := <-results
		must(t, r.err)
		names[r.entry.Path] = true
		if r.entry.Modified.IsZero() || read(t, s, r.entry.Path) != "" {
			t.Fatal(r.entry)
		}
	}
	if !names["手稿/未命名笔记 2.md"] || !names["手稿/未命名笔记 3.md"] || read(t, s, "手稿/未命名笔记.md") != "保留" {
		t.Fatal(names)
	}
	for _, dir := range []string{"", "../other", "手稿/../手稿", ".hidden", "/tmp"} {
		if _, err := s.CreateUntitled(dir); !errors.Is(err, ErrPath) {
			t.Fatalf("invalid directory %q: %v", dir, err)
		}
	}
	const name = "手稿/未命名笔记 2.md"
	const source = "\r\n\r\n**河岸**手记\r\n渡口的芦苇。\r\n"
	_, err = s.Save(name, "", source)
	must(t, err)
	catalog, err := s.Scan(nil)
	must(t, err)
	e := catalog[name]
	if e.Title() != "河岸手记" || e.Excerpt != "渡口的芦苇。" || len(catalog.Search("河岸手记", ByModified)) != 2 || read(t, s, name) != source {
		t.Fatalf("title=%q excerpt=%q", e.Title(), e.Excerpt)
	}
	catalog.Update(name, "", e.Modified)
	if entry := catalog[name]; entry.Title() != "未命名笔记 2" || entry.Excerpt != "" {
		t.Fatal(entry)
	}
	must(t, s.Rename(name, "手稿/河边.md"))
	catalog, err = s.Scan(catalog)
	must(t, err)
	if got := catalog["手稿/河边.md"].Title(); got != "河边" {
		t.Fatal(got)
	}
}

func TestFileLifecycle(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("手稿"))
	must(t, s.Create("手稿/雨.md", "初稿\r\n"))
	if err := s.Create("手稿/雨.md", "覆盖"); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if got := read(t, s, "手稿/雨.md"); got != "初稿\r\n" {
		t.Fatal(got)
	}
	_, err := s.Save("手稿/雨.md", "初稿\r\n", "定稿\r\n")
	must(t, err)
	must(t, s.Rename("手稿/雨.md", "手稿/雨夜.MD"))
	must(t, s.Rename("手稿", "归档"))
	if got := read(t, s, "归档/雨夜.MD"); got != "定稿\r\n" {
		t.Fatal(got)
	}
	must(t, s.Create("占用.md", "保留"))
	if err := s.Rename("归档/雨夜.MD", "占用.md"); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	must(t, s.Delete("归档/雨夜.MD"))
	must(t, s.Create("归档/另一篇.md", ""))
	must(t, s.Delete("归档"))
	if _, err := s.Read("归档/另一篇.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if got := read(t, s, "占用.md"); got != "保留" {
		t.Fatal(got)
	}
}

func TestSearchAndSort(t *testing.T) {
	s := workspace(t)
	must(t, s.Mkdir("field"))
	must(t, s.Create("field/雨.md", "Storm\n屋檐"))
	must(t, s.Create("a.md", "旧闻"))
	must(t, s.Create("b.MD", "新篇"))
	must(t, os.WriteFile(filepath.Join(s.Dir(), "ignore.txt"), []byte("storm"), 0o644))
	start := time.Unix(1_700_000_000, 0)
	for i, name := range []string{"field/雨.md", "a.md", "b.MD"} {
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
	for _, q := range []string{"雨", " STorM ", "屋檐", "FIELd"} {
		if got := names(q, ByName); !slices.Equal(got, []string{"field", "field/雨.md"}) {
			t.Errorf("%q: %v", q, got)
		}
	}
	if got := names("", ByModified); !slices.Equal(got, []string{"field", "b.MD", "a.md", "field/雨.md"}) {
		t.Fatal(got)
	}
	if got := names("", ByName); !slices.Equal(got, []string{"field", "a.md", "b.MD", "field/雨.md"}) {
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
		_, err := s.Prepare(state)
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
	a, err := workspace(t).Prepare(config)
	must(t, err)
	b, err := workspace(t).Prepare(config)
	must(t, err)
	settings := Session{Current: "日记.md", Dark: true, Order: ByModified}
	must(t, a.Save(settings))
	got, err := a.Load()
	must(t, err)
	if got != settings {
		t.Fatal(got)
	}
	got, err = b.Load()
	must(t, err)
	if got != (Session{}) {
		t.Fatal("preferences leaked to another workspace", got)
	}
	must(t, os.WriteFile(a.path, []byte(`{"current":"日记.md","mode":"split","dark":true}`), 0o600))
	legacy, err := a.Load()
	must(t, err)
	if legacy.Current != "日记.md" || !legacy.Dark {
		t.Fatal("old workspace session lost", legacy)
	}
	must(t, os.WriteFile(a.path, []byte("{broken"), 0o600))
	if got, err := a.Load(); err == nil || got != (Session{}) {
		t.Fatal(got, err)
	}
	must(t, a.Save(settings))
	got, err = a.Load()
	must(t, err)
	if got != settings {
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
	state, err := s.prepare(filepath.Join(alias, "Library", "Mu"), true)
	must(t, err)
	must(t, state.Save(Session{Dark: true}))
	must(t, s.Delete("方法"))
	must(t, s.Delete("雨落在三种屋面.md"))
	must(t, s.Close())
	must(t, os.Rename(original, moved))
	s, err = Open(filepath.Join(moved, "Documents", "notes"))
	must(t, err)
	defer s.Close()
	state, err = s.prepare(filepath.Join(moved, "Library", "Mu"), true)
	must(t, err)
	got, err := state.Load()
	must(t, err)
	c, err := s.Scan(nil)
	must(t, err)
	if !got.Dark || len(c) != 0 {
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
	raw := "# 河岸\n\n沿岸的**青石**仍然温热，见[手记](notes.md)。\n\n> 第二天再来。\n\n" + strings.Repeat("水", 1000) + "NeedleFarFromPreview"
	must(t, files.Create("河岸.md", raw))
	c, err := files.Scan(nil)
	must(t, err)
	e := c["河岸.md"]
	if e.Title() != "河岸" || !strings.HasPrefix(e.Excerpt, "沿岸的青石仍然温热，见手记。\n\n第二天再来。") || strings.Contains(e.Excerpt, "Needle") || !utf8.ValidString(e.Excerpt) {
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
	must(t, os.WriteFile(filepath.Join(f.Dir(), "图.png"), []byte("image data"), 0600))
	must(t, os.Symlink(filepath.Join(f.Dir(), "图.png"), filepath.Join(f.Dir(), "别名.png")))
	b, err := f.ReadImage("图.png")
	must(t, err)
	if string(b) != "image data" {
		t.Fatal(string(b))
	}
	for _, name := range []string{"../图.png", "/图.png", ".private/a.png", "别名.png", "A.md"} {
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
