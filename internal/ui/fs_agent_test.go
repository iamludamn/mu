package ui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestLocalFSAgentClosedLoop(t *testing.T) {
	const original = "# 方案\n\n## 背景\n原始描述。\n\n## 实现\n旧实现。\n"
	const step1 = "# 方案\n\n## 背景\n展开后的第一版。\n\n## 实现\n旧实现。\n"
	const finalText = "# 方案\n\n## 背景\n展开后的详细背景。\n补充第二句。\n\n## 实现\n旧实现。\n"
	const afterPush = "# 方案\n\n## 背景\n展开后的详细背景。\n补充第二句。\n\n## 实现\n全新实现。\n"

	a, tt, timelines := collaborationTest(t, original, true)

	// User highlights "原始描述。" and leaves a comment.
	const phrase = "原始描述。"
	start := strings.Index(original, phrase)
	a.page.state.Select(start, start+len(phrase))
	tt.Frame()
	tt.Key(commandKey()|ui.Shift, ui.KeyM)
	tt.Type("把这里展开一下")
	tt.Key(commandKey(), ui.KeyEnter)
	if len(a.page.state.TextBackgrounds) != 1 {
		t.Fatalf("expected active comment highlight, got %+v", a.page.state.TextBackgrounds)
	}

	// Local AI edits the file directly on disk twice in quick succession (burst).
	diskPath, err := a.files.NotePath(a.current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskPath, []byte(step1), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()

	if err := os.WriteFile(diskPath, []byte(finalText), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()

	// Editor hot-reloaded, burst coalesced into 1 update, missing quote no longer highlighted, unread dot lit.
	if got := a.page.state.Buffer.String(); got != finalText {
		t.Fatalf("editor did not hot-reload FS edit: got %q", got)
	}
	if len(a.events) != 2 {
		t.Fatalf("expected 2 events (1 comment + 1 coalesced FS update), got %+v", a.events)
	}
	if !a.events[0].OpenComment() || len(a.page.state.TextBackgrounds) != 0 {
		t.Fatalf("FS edit changed comment state or retained missing highlight: comment=%+v bg=%+v", a.events[0], a.page.state.TextBackgrounds)
	}
	ev := a.events[1]
	if ev.Kind != collab.KindUpdate || ev.Author != collab.AuthorAgent || ev.Before != original || ev.After != finalText {
		t.Fatalf("unexpected FS update event: %+v", ev)
	}
	if ev.Summary != collab.DefaultSummary {
		t.Fatalf("expected default summary %q, got %q", collab.DefaultSummary, ev.Summary)
	}
	if !a.unreadAgent {
		t.Fatal("expected unread agent indicator after FS edit")
	}

	// Open collaboration stream, inspect monochrome Diff, undo, and verify no spurious AI event.
	tt.Key(commandKey(), ui.KeyBackslash)
	if a.unreadAgent {
		t.Fatal("opening stream must clear unread state")
	}
	if err := tt.Click(ev.Summary); err != nil {
		t.Fatalf("could not open diff for FS update %q: %v", ev.Summary, err)
	}
	if a.diffEventID != ev.ID || a.diff.count != 1 {
		t.Fatalf("unexpected diff state: id=%q count=%d", a.diffEventID, a.diff.count)
	}
	if err := tt.Click("撤销此次改动"); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
	if a.page.state.Buffer.String() != original {
		t.Fatalf("undo did not restore original: %q", a.page.state.Buffer.String())
	}
	a.Refresh()
	tt.Frame()
	if len(a.events) != 2 || !a.events[1].Reverted {
		t.Fatalf("undo must not create a new AI event and must mark reverted: %+v", a.events)
	}

	// Re-restore to the AI version; still no spurious event.
	if err := tt.Click(ev.Summary); err != nil {
		t.Fatalf("re-open diff failed: %v", err)
	}
	if err := tt.Click("恢复到此版"); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if a.page.state.Buffer.String() != finalText {
		t.Fatalf("restore did not apply finalText: %q", a.page.state.Buffer.String())
	}
	a.Refresh()
	if len(a.events) != 2 || a.events[1].Reverted {
		t.Fatalf("restore must not create a new event and must clear reverted: %+v", a.events)
	}

	// Sync to mu-server and verify the coalesced event uploads cleanly; later FS edit creates a new event.
	notebook, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer notebook.Close()
	server := httptest.NewServer(notebook.Handler("test"))
	defer server.Close()
	client, err := cloud.NewClient(server.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.SyncWithOptions(t.Context(), a.files, a.cloud.stateFile, cloud.SyncOptions{Collaboration: timelines})
	if err != nil {
		t.Fatal(err)
	}
	a.applyCloudResult(res, nil)
	tt.Frame()

	// Next FS edit after cloud push must start a new event (never mutate pushed event ID).
	if err := os.WriteFile(diskPath, []byte(afterPush), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()
	if len(a.events) != 3 {
		t.Fatalf("expected 3 events after post-push FS edit, got %+v", a.events)
	}
	if a.events[2].ID == ev.ID || a.events[2].Before != finalText || a.events[2].After != afterPush {
		t.Fatalf("post-push FS edit should be a distinct event: %+v", a.events[2])
	}
	if a.events[2].Summary != collab.DefaultSummary {
		t.Fatalf("expected default summary %q, got %q", collab.DefaultSummary, a.events[2].Summary)
	}
}

func TestLocalFSHumanEditBreaksCoalescing(t *testing.T) {
	const v0 = "# 笔记\n\n第一行。\n"
	const v1 = "# 笔记\n\nAI 第一改。\n"
	const v2 = "# 笔记\n\nAI 第一改。人工补充。\nAI 第二改。\n"

	a, tt, _ := collaborationTest(t, v0, true)
	diskPath, err := a.files.NotePath(a.current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskPath, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()
	if len(a.events) != 1 {
		t.Fatalf("expected 1 AI event, got %+v", a.events)
	}
	firstID := a.events[0].ID

	// Human edits inside Mu and flushes.
	a.page.state.Select(len(v1)-1, len(v1)-1)
	tt.Type("人工补充。")
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	vHuman := a.page.state.Buffer.String()

	// AI edits via FS right after human edit -> must NOT coalesce into firstID.
	if err := os.WriteFile(diskPath, []byte(v2), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()
	if len(a.events) != 2 {
		t.Fatalf("human edit must break coalescing: got %+v", a.events)
	}
	if a.events[1].ID == firstID || a.events[1].Before != vHuman || a.events[1].After != v2 {
		t.Fatalf("expected second event starting from human version %q, got %+v", vHuman, a.events[1])
	}
}

func TestLocalFSOfflineEditAndNewFileOnRelaunch(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(t.TempDir(), "collab.db")
	syncFile := filepath.Join(t.TempDir(), "sync.db")

	const oldA = "# 日记\n\n旧内容。\n"
	const newA = "# 日记\n\n离线被 AI 修改的内容。\n"
	const newB = "# AI 新建笔记\n\n第一段。\n"

	// Session 1: open and seed baselines, then close cleanly.
	files1, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := files1.Create("A.md", oldA); err != nil {
		t.Fatal(err)
	}
	app1, err := New(files1, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	tl1, err := collab.Open(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	app1.StartCloud(syncFile, nil, "", nil, tl1)
	app1.StopCloud()
	tl1.Close()
	files1.Close()

	// While Mu is closed, local AI edits A.md and creates B.md directly on disk.
	if err := os.WriteFile(filepath.Join(dir, "A.md"), []byte(newA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "B.md"), []byte(newB), 0o644); err != nil {
		t.Fatal(err)
	}

	// Session 2: relaunch Mu and attach the same collab store.
	files2, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer files2.Close()
	app2, err := New(files2, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	tl2, err := collab.Open(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer tl2.Close()
	app2.StartCloud(syncFile, nil, "", nil, tl2)
	defer app2.StopCloud()

	if len(app2.events) != 1 || app2.events[0].Before != oldA || app2.events[0].After != newA {
		t.Fatalf("offline edit on A.md not captured: %+v", app2.events)
	}
	if !app2.unreadAgent {
		t.Fatal("expected unread dot to light up for offline AI edit on relaunch")
	}
	eventsB, err := tl2.Events("B.md")
	if err != nil || len(eventsB) != 1 || eventsB[0].Before != "" || eventsB[0].After != newB || eventsB[0].Summary != collab.DefaultSummary {
		t.Fatalf("offline AI-created B.md not captured: %+v %v", eventsB, err)
	}
}

func TestLocalFSDirtyDraftConflictThenDiscardCapturesAgentEdit(t *testing.T) {
	const original = "# 笔记\n\n原文。\n"
	const aiEdit = "# 笔记\n\nAI 盘上修改。\n"

	a, tt, _ := collaborationTest(t, original, true)
	diskPath, err := a.files.NotePath(a.current)
	if err != nil {
		t.Fatal(err)
	}

	// User has unsaved typing in buffer while AI modifies disk.
	a.page.state.Buffer.Edit(editor.Edit{Text: "草稿 "})
	a.edited()
	if err := os.WriteFile(diskPath, []byte(aiEdit), 0o644); err != nil {
		t.Fatal(err)
	}

	// Refresh must protect the dirty buffer and not prematurely drop user edits.
	a.Refresh()
	if !a.draft.State().Dirty || len(a.events) != 0 {
		t.Fatalf("dirty draft must be protected: state=%+v events=%+v", a.draft.State(), a.events)
	}
	if err := a.Flush(); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("expected ErrConflict on flush, got %v", err)
	}

	// User discards draft to accept disk -> AI's change is captured as an AuthorAgent event.
	a.form(discardDraft, a.current)
	a.submit()
	tt.Frame()
	if a.text != aiEdit || len(a.events) != 1 || a.events[0].Before != original || a.events[0].After != aiEdit {
		t.Fatalf("discarding conflicted draft should capture AI FS edit: text=%q events=%+v", a.text, a.events)
	}
}

func TestMCPPullDoesNotDuplicateLocalFSEvent(t *testing.T) {
	const initial = "# 协作\n\n原始正文。\n"
	const mcpUpdated = "# 协作\n\nMCP 改写后的正文。\n"

	a, tt, timelines := collaborationTest(t, initial, true)
	notebook, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer notebook.Close()
	server := httptest.NewServer(notebook.Handler("test"))
	defer server.Close()
	client, err := cloud.NewClient(server.URL, "test")
	if err != nil {
		t.Fatal(err)
	}

	sync := func() {
		t.Helper()
		res, err := client.SyncWithOptions(t.Context(), a.files, a.cloud.stateFile, cloud.SyncOptions{Collaboration: timelines})
		if err != nil {
			t.Fatal(err)
		}
		a.applyCloudResult(res, nil)
		tt.Frame()
	}
	sync()

	agent := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, nil)
	session, err := agent.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: testAgentTransport{}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "write_note",
		Arguments: map[string]string{
			"path":     a.current,
			"content":  mcpUpdated,
			"revision": cloud.Revision(initial),
			"summary":  "MCP 意图摘要",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("MCP write_note failed: %+v %v", res, err)
	}

	sync()
	a.Refresh()
	tt.Frame()

	if a.text != mcpUpdated {
		t.Fatalf("expected MCP update on disk/editor, got %q", a.text)
	}
	if len(a.events) != 1 || a.events[0].Summary != "MCP 意图摘要" {
		t.Fatalf("MCP pull must not create duplicate local-FS event: %+v", a.events)
	}
}
