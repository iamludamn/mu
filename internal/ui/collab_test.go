package ui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func collaborationTest(t *testing.T, body string, reduceMotion bool) (*App, *ui.Tester, *collab.Store) {
	t.Helper()
	a := writingApp(t, body)
	timelines, err := collab.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Flush(); err != nil {
			t.Error(err)
		}
		timelines.Close()
	})
	a.StartCloud(filepath.Join(t.TempDir(), "sync.db"), nil, "", nil, timelines)
	tt := ui.NewTesterWith(a.View, 920, 740, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduceMotion}})
	return a, tt, timelines
}

func TestCollaborationLayersAndShortcuts(t *testing.T) {
	a, tt, _ := collaborationTest(t, "# Crossing\n\nSome prose.", false)
	sheet, _ := tt.Find("Note sheet")
	if a.sidebarOpen || a.collabOpen || a.Session().SidebarOpen {
		t.Fatal("panels must start closed")
	}
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	tt.Advance(230 * time.Millisecond)
	tt.Key(commandKey(), ui.KeyBackslash)
	tt.Advance(110 * time.Millisecond)
	moving, _ := tt.Find("Note sheet")
	right := func(r ui.Rect) float32 { return r.X + r.W }
	if a.sidebarOpen || !a.collabOpen || right(moving) >= right(sheet) || right(moving) <= right(sheet)-collabWidth {
		t.Fatalf("opening frame: sheet=%+v moving=%+v left=%t right=%t", sheet, moving, a.sidebarOpen, a.collabOpen)
	}
	tt.Advance(160 * time.Millisecond)
	open, _ := tt.Find("Note sheet")
	if open.X != sheet.X || right(open) != right(sheet)-collabWidth {
		t.Fatalf("open sheet: %+v", open)
	}
	tt.Key(commandKey(), ui.KeyBackslash)
	tt.Advance(230 * time.Millisecond)
	if a.collabOpen {
		t.Fatal("keyboard did not close stream")
	}

	tt.Move(right(sheet)-5, 300)
	if tt.Cursor() != ui.CursorResizeEW {
		t.Fatalf("edge cursor: %v", tt.Cursor())
	}
	tt.Press(right(sheet)-5, 300)
	tt.Move(right(sheet)-110, 300)
	dragged, _ := tt.Find("Note sheet")
	if right(dragged) >= right(sheet) || right(dragged) <= right(open) {
		t.Fatalf("edge did not follow pointer: %+v", dragged)
	}
	tt.Release(right(sheet)-110, 300)
	tt.Advance(230 * time.Millisecond)
	if !a.collabOpen {
		t.Fatal("left drag did not open stream")
	}
	tt.Press(right(open)-5, 300)
	tt.Move(right(open)+100, 300)
	tt.Release(right(open)+100, 300)
	tt.Advance(230 * time.Millisecond)
	if a.collabOpen {
		t.Fatal("right drag did not close stream")
	}

	tt.Key(commandKey(), ui.KeyK)
	tt.Type("Toggle timeline")
	tt.Key(0, ui.KeyEnter)
	if !a.collabOpen || a.dialog.open {
		t.Fatal("palette did not open stream")
	}
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	if a.collabOpen || !a.sidebarOpen {
		t.Fatal("outline and stream are not mutually exclusive")
	}
	tt.Key(commandKey(), ui.KeyBracketLeft)
	if !a.home {
		t.Fatal("keyboard did not return to library")
	}
}

func TestSelectionCommentAndAgentSync(t *testing.T) {
	for _, tool := range []string{"post_comment", "write_note"} {
		t.Run(tool, func(t *testing.T) {
			const phrase = "渡口"
			const body = "# Route\n\n沿着<u>渡口</u>走。"
			a, tt, timelines := collaborationTest(t, body, true)
			notebook, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer notebook.Close()
			handler := notebook.Handler("test")
			server := httptest.NewServer(handler)
			defer server.Close()
			client, err := cloud.NewClient(server.URL, "test")
			if err != nil {
				t.Fatal(err)
			}
			sync := func() cloud.Result {
				t.Helper()
				res, err := client.SyncWithOptions(t.Context(), a.files, a.cloud.stateFile, cloud.SyncOptions{Collaboration: timelines})
				if err != nil {
					t.Fatal(err)
				}
				a.applyCloudResult(res, nil)
				tt.Frame()
				return res
			}
			sync()

			start := strings.Index(body, phrase)
			a.page.state.Select(start, start+len(phrase))
			tt.Frame()
			pill, ok := tt.Find("评论")
			area, _ := tt.Find("Note body")
			caret, _ := a.page.state.Rect(start)
			if !ok || pill.Y >= area.Y+caret.Y || pill.X < area.X || pill.X+pill.W > area.X+area.W {
				t.Fatalf("selection pill %+v not above selection in editor %+v, caret %+v, selection %+v, eligible %t, comment %+v", pill, area, caret, a.page.state.Selection(), a.canComment(), a.comment)
			}
			if err := tt.Click("评论"); err != nil || !tt.Focused("写下评论") {
				t.Fatalf("composer did not get focus: %v", err)
			}
			tt.Type("draft to cancel")
			tt.Key(0, ui.KeyEscape)
			if a.comment.open || a.page.state.Selection().Empty() || a.page.state.Buffer.String() != body {
				t.Fatal("Escape disturbed the selected document")
			}
			tt.Key(commandKey()|ui.Shift, ui.KeyM)
			if !a.comment.open || !tt.Focused("写下评论") {
				t.Fatal("shortcut did not reopen the composer")
			}
			tt.ClickAt(area.X+area.W-10, area.Y+area.H-10)
			if a.comment.open {
				t.Fatal("outside click did not dismiss the composer")
			}

			a.page.state.Select(start, start+len(phrase))
			tt.Frame()
			tt.Key(commandKey()|ui.Shift, ui.KeyM)
			a.cloud.request = make(chan struct{}, 1)
			tt.Type("Check the crossing")
			tt.Key(0, ui.KeyEnter)
			if !a.comment.open || a.comment.body != "Check the crossing\n" {
				t.Fatalf("Enter should insert newline: %+v", a.comment)
			}
			tt.Type("Second line")
			tt.Key(commandKey(), ui.KeyEnter)
			select {
			case <-a.cloud.request:
			default:
				t.Fatal("comment did not request immediate sync")
			}
			events, err := timelines.Events(a.current)
			if err != nil || len(events) != 1 || events[0].Kind != collab.KindComment ||
				events[0].Quote != phrase || events[0].Body != "Check the crossing\nSecond line" || a.comment.open {
				t.Fatalf("posted events: %+v, %v", events, err)
			}
			want := editor.TextBackground{Start: start, End: start + len(phrase), Color: ui.RGBA(251, 222, 108, 107)}
			if bg := a.page.state.TextBackgrounds; len(bg) != 1 || bg[0] != want {
				t.Fatalf("exact source highlight: %+v", bg)
			}
			sync()

			agent := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, nil)
			transport := &mcp.StreamableClientTransport{
				Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: testAgentTransport{}},
			}
			session, err := agent.Connect(t.Context(), transport, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			args := map[string]string{"path": a.current}
			if tool == "post_comment" {
				args["body"] = "Checked the crossing"
				args["reply_to"] = events[0].ID
			} else {
				if res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_timeline", Arguments: args}); err != nil || res.IsError {
					t.Fatalf("read comment: %v %v", res, err)
				}
				args["content"], args["revision"] = body+" Reviewed.", cloud.Revision(body)
				args["summary"] = "Review the crossing"
			}
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
			if err != nil || result.IsError {
				t.Fatalf("%s: %+v %v", tool, result, err)
			}
			if res := sync(); !res.EventsChanged {
				t.Fatalf("Agent timeline not pulled: %+v", res)
			}
			if len(a.events) != 2 || a.events[0].OpenComment() || len(a.page.state.TextBackgrounds) != 0 || !a.unreadAgent {
				t.Fatalf("live refresh failed: %+v highlights=%+v unread=%t", a.events, a.page.state.TextBackgrounds, a.unreadAgent)
			}
			if tool == "write_note" {
				if ev := a.events[1]; ev.Kind != collab.KindUpdate || ev.Author != collab.AuthorAgent || ev.After != args["content"] ||
					a.page.state.Buffer.String() != args["content"] {
					t.Fatalf("live Agent update did not refresh: %+v", ev)
				}
			}
			tt.Key(commandKey(), ui.KeyBackslash)
			if a.unreadAgent {
				t.Fatal("viewing the stream should clear unread state")
			}
			if tool == "write_note" {
				if _, ok := tt.AccessByRole(ui.RoleButton, args["summary"]); !ok {
					t.Fatal("Agent update missing from event stream")
				}
			}
			if err := tt.Click("「" + phrase + "」"); err != nil || a.page.commentPulse != phrase {
				t.Fatalf("quote did not locate original prose: %v", err)
			}
			if bg := a.page.state.TextBackgrounds; len(bg) != 1 || bg[0] != want {
				t.Fatalf("temporary highlight: %+v", bg)
			}
			a.page.commentPulseUntil = time.Now().Add(-time.Second)
			tt.Frame()
			if len(a.page.state.TextBackgrounds) != 0 {
				t.Fatal("temporary highlight did not clear")
			}
		})
	}
}

type testAgentTransport struct{}

func (rt testAgentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer test")
	return http.DefaultTransport.RoundTrip(req)
}

func TestBlockDiffReviewAndLosslessRestore(t *testing.T) {
	const initial = "# Note\n\nFirst draft.\n\nShared.\n\nOld ending."
	const middle = "# Note\n\nSecond draft.\n\nShared.\n\nOld ending."
	const latest = "# Note\n\nThird draft.\n\nShared.\n\nNew ending."
	a, tt, timelines := collaborationTest(t, latest, true)
	add := func(ev collab.Event) collab.Event {
		t.Helper()
		ev, err := timelines.Append(a.current, ev)
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	earlier := add(collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorAgent,
		Before: initial, After: middle, Summary: "Revise the first draft"})
	current := add(collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorAgent,
		Before: middle, After: latest, Summary: "Revise introduction and ending"})
	add(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser,
		Quote: "Shared.", Body: "Keep this paragraph"})
	add(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: "Kept it"})
	legacy := add(collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorUser,
		Before: latest, After: latest + " Legacy edit."})
	tt.Key(commandKey(), ui.KeyBackslash)

	for _, entry := range tt.AccessAll() {
		if entry.Name == legacy.Summary || entry.Name == "你" || entry.Name == "助手" || entry.Name == shortcut("\\") {
			t.Fatalf("unexpected visible label %q", entry.Name)
		}
		if entry.Role == ui.RoleTextField && entry.Name != "Note body" {
			t.Fatalf("stream contains an input: %q", entry.Name)
		}
	}
	if button, ok := tt.AccessByRole(ui.RoleButton, collabLabel); !ok || button.Description != collabLabel+" ("+shortcut("\\")+")" {
		t.Fatalf("timeline shortcut should be in the tooltip: %+v", button)
	}

	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	find := func(label string) {
		t.Helper()
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %q", label)
		}
	}
	a.page.state.Select(3, 6)
	tt.Frame()
	sel := a.page.state.Selection()
	click(current.Summary)
	if a.diffEventID != current.ID || a.diff.count != 2 {
		t.Fatalf("opened diff: %+v", a.diff)
	}
	if _, ok := tt.Find("Note body"); ok {
		t.Fatal("editable body visible during review")
	}
	for _, label := range []string{"1 / 2", "∧", "∨", "撤销此次改动", "关闭",
		"Second draft.", "Third draft.", "New ending.", "原文", "新版"} {
		find(label)
	}
	tt.Type("cannot edit")
	if a.page.state.Buffer.String() != latest {
		t.Fatal("review changed the note")
	}
	tt.Key(0, ui.KeyDown)
	find("2 / 2")
	click("∧")
	find("1 / 2")
	click("∨")
	find("2 / 2")
	tt.Key(0, ui.KeyUp)
	find("1 / 2")
	tt.Key(0, ui.KeyEscape)
	find("Note body")
	if a.diffEventID != "" || a.page.state.Selection() != sel {
		t.Fatalf("review exit lost the selection: %+v", a.page.state.Selection())
	}
	click(current.Summary)
	left, _ := tt.Find("Second draft.")
	right, _ := tt.Find("Third draft.")
	if left.X >= right.X || left.Y != right.Y || left.W < 360 || left.W != right.W {
		t.Fatalf("unaligned review columns: %+v %+v", left, right)
	}
	tt.Key(0, ui.KeyEscape)
	find("Note body")
	click(current.Summary)
	click("关闭")
	find("Note body")
	click("「Shared.」")
	find("Note body")
	if a.page.commentPulse != "Shared." {
		t.Fatal("quote did not scroll back to prose")
	}
	click(current.Summary)
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	if a.diffEventID != "" || a.collabOpen || !a.sidebarOpen {
		t.Fatal("opening outline did not exit review and stream")
	}

	tt.Key(commandKey(), ui.KeyBackslash)
	a.page.state.Select(len(latest), len(latest))
	a.page.state.Insert(" Unsaved prose.")
	// Open review and undo without waiting for the autosave timer.
	click(current.Summary)
	click("撤销此次改动")
	if a.diffEventID != "" {
		t.Fatal("undo did not close review")
	}
	assertBody := func(want string) {
		t.Helper()
		saved, err := a.files.Read(a.current)
		if got := a.page.state.Buffer.String(); got != want || saved != want || err != nil {
			t.Fatalf("buffer %q, disk %q, want %q (%v)", got, saved, want, err)
		}
	}
	assertBody(middle)
	assertTimeline := func(reverted bool) {
		t.Helper()
		events, err := timelines.Events(a.current)
		if err != nil || len(events) != 5 || events[0].ID != earlier.ID || events[1].ID != current.ID ||
			events[1].Reverted != reverted || events[4].ID != legacy.ID || len(a.events) != 4 {
			t.Fatalf("history after review: %+v (%v), stream: %+v", events, err, a.events)
		}
	}
	assertTimeline(true)
	find(current.CreatedAt.Local().Format("15:04") + " · 已撤销")
	undo := func(want string) {
		t.Helper()
		tt.Key(commandKey(), ui.KeyZ)
		if err := a.Flush(); err != nil {
			t.Fatal(err)
		}
		assertBody(want)
	}
	const unsaved = latest + " Unsaved prose."
	undo(unsaved)
	assertTimeline(true)

	click(current.Summary)
	click("恢复到此版")
	assertBody(latest)
	assertTimeline(false)
	undo(unsaved)

	click(earlier.Summary)
	click("恢复到此版")
	assertBody(middle)
	undo(unsaved)
	assertTimeline(false)
}

func TestMarkdownDiffBlocks(t *testing.T) {
	const heading = "# Start"
	const list = "- one\n- two"
	const code = "```go\nfirst()\n\nsecond()\n```"
	const table = "| A | B |\n| - | - |\n| X | Y |"
	before := strings.Join([]string{heading, list, code, "A paragraph", table, "> Removed"}, "\n\n")
	after := strings.Join([]string{heading, list, code, "A revised paragraph", table, "New ending", "Another block"}, "\n\n")
	blocks := diffBlocks(before, after)
	if len(blocks) != 6 || blocks[0].common != heading || blocks[1].common != list || blocks[2].common != code ||
		blocks[4].common != table || len(blocks[3].before) != 1 || len(blocks[3].after) != 1 ||
		len(blocks[5].before) != 1 || len(blocks[5].after) != 2 {
		t.Fatalf("block diff: %+v", blocks)
	}
	for _, pair := range [][2]string{{"", code}, {code, ""}} {
		pure := diffBlocks(pair[0], pair[1])
		if len(pure) != 1 || strings.Join(pure[0].before, "") != pair[0] || strings.Join(pure[0].after, "") != pair[1] {
			t.Fatalf("one-sided hunk: %+v", pure)
		}
	}
}

func TestCompactStreamAndReview(t *testing.T) {
	const latest = "# Note\n\nNew prose"
	a, tt, timelines := collaborationTest(t, latest, true)
	tt.SetSize(390, 740)
	event, err := timelines.Append(a.current, collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorAgent,
		Before: "# Note\n\nOld prose", After: latest, Summary: "Revise the prose"})
	if err != nil {
		t.Fatal(err)
	}
	sheet, _ := tt.Find("Note sheet")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(collabLabel)
	panel, visible := tt.AccessByRole(ui.RoleGroup, collabLabel)
	open, _ := tt.Find("Note sheet")
	if !a.collabOpen || !visible || open != sheet || panel.Bounds.X <= open.X || panel.Bounds.W != collabWidth {
		t.Fatalf("expected overlay on the paper: sheet=%+v panel=%+v", open, panel)
	}
	click(collabLabel)
	if a.collabOpen {
		t.Fatal("toggle must remain accessible above the overlay")
	}
	click(collabLabel)
	click(event.Summary)
	controls, ok := tt.Find("撤销此次改动")
	if a.diffEventID != event.ID || !ok || controls.X+controls.W > open.X+open.W {
		t.Fatalf("compact review controls out of reach: %+v", controls)
	}
	click("关闭")
	if a.diffEventID != "" || !a.collabOpen {
		t.Fatal("closing review should return to the compact stream")
	}
	click("关闭事件流")
	if a.collabOpen {
		t.Fatal("clicking outside the compact stream did not close it")
	}
}

func TestDiffReviewPreservesScrolledSelection(t *testing.T) {
	body := "# Heading\n\n" + strings.Repeat("Long enough to scroll.\n\n", 100)
	a, tt, timelines := collaborationTest(t, body, true)
	tt.Key(commandKey(), ui.KeyBackslash)
	ev, err := timelines.Append(a.current, collab.Event{Kind: collab.KindUpdate, Author: collab.AuthorAgent,
		Before: "# Old heading" + strings.TrimPrefix(body, "# Heading"), After: body, Summary: "Change the heading"})
	if err != nil {
		t.Fatal(err)
	}
	a.page.scrollTo(140)
	sel := a.page.state.Buffer.Snapshot().LineStart(145)
	a.page.state.Select(sel, sel+4)
	tt.Frame()
	state := &a.page.state
	scroll, selection := state.ScrollY(), state.Selection()
	if scroll <= 0 {
		t.Fatal("test did not establish a scrolled editor")
	}
	if err := tt.Click(ev.Summary); err != nil {
		t.Fatal(err)
	}
	if a.diffEventID != ev.ID {
		t.Fatal("review did not open")
	}
	tt.Key(0, ui.KeyEscape)
	if state.ScrollY() != scroll || state.Selection() != selection {
		t.Fatalf("editor position changed: scroll %v → %v, selection %+v → %+v", scroll, state.ScrollY(), selection, state.Selection())
	}
}

func TestReopenSelectedComment(t *testing.T) {
	const body = "# 😀\n\n重复  重复"
	const quote = "重复"
	a, tt, timelines := collaborationTest(t, body, true)
	open := func(start int, want string) {
		t.Helper()
		a.page.state.Select(start, start+len(quote))
		tt.Frame()
		tt.Key(commandKey()|ui.Shift, ui.KeyM)
		if !a.comment.open || a.comment.body != want {
			t.Fatalf("composer: %+v, want %q", a.comment, want)
		}
	}
	first, last := strings.Index(body, quote), strings.LastIndex(body, quote)
	open(last, "")
	tt.Type("first")
	tt.Key(ui.Ctrl, ui.KeyEnter)
	if len(a.events) != 1 || a.events[0].QuoteStart != collab.QuoteStart(body[:last]) {
		t.Fatalf("first comment: %+v", a.events)
	}
	id := a.events[0].ID
	open(first, "")
	tt.Key(0, ui.KeyEscape)
	open(last, "first")
	one, _ := tt.Find("写下评论")
	tt.Compose("zhong", 5)
	tt.Key(commandKey(), ui.KeyEnter)
	if !a.comment.open {
		t.Fatal("IME committed a comment")
	}
	tt.Compose("", 0)
	tt.Type(" canceled")
	tt.Type(strings.Repeat("\nline", 10))
	many, _ := tt.Find("写下评论")
	if many.H <= one.H || many.H > 150 {
		t.Fatalf("expected capped comment growth: %+v to %+v", one, many)
	}
	tt.Key(0, ui.KeyEscape)
	open(last, "first")
	tt.Key(0, ui.KeyEnter)
	tt.Type("second")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if len(a.events) != 1 || a.events[0].ID != id || a.events[0].Body != "first\nsecond" {
		t.Fatalf("edit: %+v", a.events)
	}
	open(last, "first\nsecond")
	read := a.events[0]
	read.Read = true
	if _, err := timelines.Merge(a.current, []collab.Event{read}); err != nil {
		t.Fatal(err)
	}
	a.refreshEvents()
	tt.Type(" late")
	tt.Key(commandKey(), ui.KeyEnter)
	stored, err := timelines.Events(a.current)
	if err != nil || len(stored) != 1 || stored[0].Body != read.Body || !stored[0].Read {
		t.Fatalf("stale edit: %+v %v", stored, err)
	}
	tt.Key(0, ui.KeyEscape)
	open(last, "")
	tt.Type("next")
	tt.Key(commandKey(), ui.KeyEnter)
	if len(a.events) != 2 || a.events[1].Body != "next" {
		t.Fatalf("after read: %+v", a.events)
	}
}

func TestHistoricalAgentCommentDisplay(t *testing.T) {
	a, tt, timelines := collaborationTest(t, "**note**", true)
	legacy := collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: "**历史**\n`a_b`"}
	if _, err := timelines.Append(a.current, legacy); err != nil {
		t.Fatal(err)
	}
	tt.Key(commandKey(), ui.KeyBackslash)
	if _, ok := tt.Find("历史\na_b"); !ok {
		t.Fatalf("missing plain text reply: %+v", a.events)
	}
	raw, err := timelines.Events(a.current)
	if err != nil || len(raw) != 1 || raw[0].Body != legacy.Body {
		t.Fatalf("history was rewritten: %+v %v", raw, err)
	}
}

func TestTimelineClickAndEdit(t *testing.T) {
	const doc = "# 选择\n\n| 列一 | 列二 |\n| --- | --- |\n| 重复 | 重复 |\n\n正文"
	a, tt, store := collaborationTest(t, doc, true)
	add := func(ev collab.Event) collab.Event {
		t.Helper()
		ev.Kind = collab.KindComment
		out, err := store.Append(a.current, ev)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	at := strings.LastIndex(doc, "重复")
	original := add(collab.Event{Author: collab.AuthorUser, Body: "表格评论", Quote: "重复", QuoteStart: collab.QuoteStart(doc[:at])})
	add(collab.Event{Author: collab.AuthorAgent, ReplyTo: original.ID, Body: "已回复"})
	add(collab.Event{Author: collab.AuthorUser, Body: "已读评论", Quote: "正文", Read: true})
	add(collab.Event{Author: collab.AuthorUser, Body: "旧引文", Quote: "重复", Read: true})
	tt.Key(commandKey(), ui.KeyBackslash)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	if _, ok := tt.Find("编辑"); ok {
		t.Fatal("read-only events offered editing")
	}
	click("旧引文")
	if a.page.commentPulse != "" {
		t.Fatal("ambiguous quote navigated")
	}
	click("已回复")
	if a.page.commentPulse != "重复" || a.page.commentPulseByte != at {
		t.Fatalf("wrong reply anchor %q %d", a.page.commentPulse, a.page.commentPulseByte)
	}
	click("已读评论")
	if a.page.commentPulse != "正文" {
		t.Fatal("body click did not locate")
	}
	tt.Key(commandKey(), ui.KeyA)
	tt.Key(commandKey(), ui.KeyC)
	if tt.Clipboard() != "已读评论" {
		t.Fatalf("comment copy: %q", tt.Clipboard())
	}
	draft := add(collab.Event{Author: collab.AuthorUser, Body: "无锚点"})
	a.refreshEvents()
	tt.Frame()
	click("编辑")
	if !tt.Focused("编辑评论") {
		t.Fatal("missing editor focus")
	}
	tt.Type("撤销")
	tt.Key(0, ui.KeyEscape)
	if !a.collabOpen || a.editing != nil {
		t.Fatal("Escape should only cancel edit")
	}
	click("编辑")
	tt.Key(0, ui.KeyEnter)
	tt.Compose("bu", 2)
	tt.Key(commandKey(), ui.KeyEnter)
	if a.editing == nil {
		t.Fatal("submitted preedit")
	}
	tt.Compose("", 0)
	tt.Type("补充")
	tt.Key(ui.Ctrl, ui.KeyEnter)
	got := a.events[4]
	if len(a.events) != 5 || got.ID != draft.ID || got.Version != 1 || got.Body != "无锚点\n补充" || !got.CreatedAt.Equal(draft.CreatedAt) {
		t.Fatalf("edit: %+v", got)
	}
	click("编辑")
	tt.Type("未提交")
	got.Read = true
	if _, err := store.Merge(a.current, []collab.Event{got}); err != nil {
		t.Fatal(err)
	}
	a.refreshEvents()
	tt.Frame()
	tt.Key(commandKey(), ui.KeyEnter)
	if a.editing == nil || a.events[4].Body != got.Body {
		t.Fatal("stale draft replaced a read comment")
	}
	click("取消")
	if _, ok := tt.Find("编辑"); ok {
		t.Fatal("read comment still editable")
	}
	if a.page.state.Buffer.String() != doc {
		t.Fatal("document changed")
	}
}

func TestTimelineSettlement(t *testing.T) {
	a, tt, store := collaborationTest(t, "甲乙", true)
	for _, ev := range []collab.Event{
		{ID: "a", Author: collab.AuthorUser, Body: "第一处", Quote: "甲", Read: true},
		{ID: "b", Author: collab.AuthorUser, Body: "第二处", Quote: "乙", Read: true},
		{ID: "summary", Author: collab.AuthorAgent, Body: "一起处理\n请看正文", Settles: []collab.CommentRef{{ID: "a"}, {ID: "b"}}},
	} {
		ev.Kind = collab.KindComment
		if _, err := store.Append(a.current, ev); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(commandKey(), ui.KeyBackslash)
	if _, found := tt.Find("已处理 2 条评论"); !found {
		t.Fatal("missing summary count")
	}
	if _, found := tt.Find("编辑"); found {
		t.Fatal("settled comment editable")
	}
	if err := tt.Click("一起处理\n请看正文"); err != nil || a.page.commentPulse != "" {
		t.Fatalf("summary jumped: %v", err)
	}
	if err := tt.Click("第二处"); err != nil || a.page.commentPulse != "乙" {
		t.Fatalf("lost original link: %v", err)
	}
}
