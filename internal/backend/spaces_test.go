package backend

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	bolt "go.etcd.io/bbolt"
)

func rejectSpace(t *testing.T, s *mcp.ClientSession, name string, args any) {
	t.Helper()
	r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || !r.IsError || r.StructuredContent != nil {
		t.Fatalf("expected %s to reject without exposing document data: %+v %v", name, r, err)
	}
}

// Exercise the same wire format both directly over HTTP and through RunBridge.
func checkSpaces(t *testing.T, s *mcp.ClientSession, tools []*mcp.Tool) {
	t.Helper()
	public := map[string]bool{"mu_edit": true, "mu_select": true, "mu_view": true, "mu_propose": true}
	private := map[string]bool{"mu_space_read": true, "mu_space_save": true, "mu_space_comment": true, "mu_space_publish": true, "mu_confirm_selection": true, "mu_apply_proposal": true}
	bundled := previewHTML() != ""
	for _, tool := range tools {
		ui, _ := tool.Meta["ui"].(map[string]any)
		if public[tool.Name] {
			if (ui["resourceUri"] == previewURI) != bundled || tool.Annotations == nil || tool.Annotations.ReadOnlyHint != (tool.Name != "mu_edit") {
				t.Fatalf("bad card metadata: %+v", tool)
			}
			delete(public, tool.Name)
		}
		if private[tool.Name] {
			if !reflect.DeepEqual(ui["visibility"], []any{"app"}) {
				t.Fatalf("expected app-only: %+v", tool)
			}
			delete(private, tool.Name)
		}
	}
	if len(public)+len(private) != 0 {
		t.Fatalf("missing tools: %v %v", public, private)
	}
	create := callCollab[editResult](t, s, "mu_edit", map[string]any{"markdown": "", "display_mode": "fullscreen"})
	if create.SpaceID == "" || create.Revision == "" || create.Intent != "edit" || create.DisplayMode != "fullscreen" {
		t.Fatal(create)
	}
	const markdown = "🌿\r\n桥和桥\n不公开的段落"
	save := spaceSaveInput{spaceVersion{create.SpaceID, create.Revision}, markdown}
	d := callCollab[editResult](t, s, "mu_space_save", save)
	if d.Markdown != markdown || d.SpaceID != create.SpaceID || d.Revision == create.Revision {
		t.Fatal(d)
	}
	rejectSpace(t, s, "mu_space_save", save)
	read := callCollab[editResult](t, s, "mu_space_read", spaceReadInput{SpaceID: d.SpaceID})
	if !reflect.DeepEqual(read, d) {
		t.Fatalf("read %v want %v", read, d)
	}
	poll := callCollab[map[string]any](t, s, "mu_space_read", spaceReadInput{d.SpaceID, d.Revision})
	if len(poll) != 3 || poll["unchanged"] != true {
		t.Fatal(poll)
	}
	view := map[string]any{"space_id": d.SpaceID, "revision": d.Revision, "display_mode": "pip", "quote": "桥", "quote_start": 7}
	v := callCollab[viewResult](t, s, "mu_view", view)
	if v.Intent != "view" || v.Markdown != "桥" || v.QuoteStart != 7 || v.DisplayMode != "pip" {
		t.Fatal(v)
	}
	partial := reviewInput{SpaceID: d.SpaceID, Revision: d.Revision, Summary: "换地点", Quote: "桥", QuoteStart: 7, Replacement: new("船")}
	p := callCollab[reviewResult](t, s, "mu_propose", partial)
	if p.ProposalID == "" || p.Intent != "propose" || p.Path != "" || p.Before != "桥" || p.After != "船" {
		t.Fatal(p)
	}
	rejectSpace(t, s, "mu_apply_proposal", applyInput{p.ProposalID, false})
	if got := callCollab[editResult](t, s, "mu_edit", editInput{SpaceID: d.SpaceID}); got.Revision != d.Revision {
		t.Fatal("proposal mutated draft")
	}
	apply := applyInput{p.ProposalID, true}
	accepted := callCollab[acceptResult](t, s, "mu_apply_proposal", apply)
	rejectSpace(t, s, "mu_apply_proposal", apply)
	updated := callCollab[editResult](t, s, "mu_edit", editInput{SpaceID: d.SpaceID})
	if updated.Revision != accepted.Revision || updated.Markdown != "🌿\r\n桥和船\n不公开的段落" {
		t.Fatal(updated)
	}
	pick := callCollab[pickerResult](t, s, "mu_select", pickerInput{Prompt: "选择范围", Options: []optionInput{{SpaceID: d.SpaceID, ID: "A", Quote: "船"}}})
	if pick.Intent != "select" || pick.SelectionID == "" || pick.DisplayMode != "inline" {
		t.Fatal(pick)
	}
	scope := callCollab[selectionResult](t, s, "mu_confirm_selection", selectionInput{SelectionID: pick.SelectionID, IDs: []string{"A"}})
	if len(scope.Options) != 1 || scope.Options[0].QuoteStart != 7 || scope.Options[0].Revision != updated.Revision {
		t.Fatal(scope)
	}
}

func TestSpacesHTTP(t *testing.T) {
	n, _, s := collabServer(t)
	tools, err := s.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkSpaces(t, s, tools.Tools)
	if m, err := n.manifest(); err != nil || len(m.Notes)+len(m.EventRevisions) != 0 {
		t.Fatal("draft entered sync", m, err)
	}
}

func TestSpaceCommentsAndPublish(t *testing.T) {
	n, _, s := collabServer(t)
	original := "🌦\r\n桥\n码头"
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: &original})
	v := spaceVersion{d.SpaceID, d.Revision}
	c := spaceCommentInput{spaceVersion: v, Quote: "桥", Body: "换一个地点", QuoteStart: 4}
	rejectSpace(t, s, "mu_space_comment", c)
	c.QuoteStart = 5
	first := callCollab[spaceCommentResult](t, s, "mu_space_comment", c)
	if first.Event.ID == "" || first.Revision == d.Revision {
		t.Fatal(first)
	}
	rejectSpace(t, s, "mu_space_comment", c)
	c.ID, c.Revision, c.Body = first.Event.ID, first.Revision, "改成咖啡馆"
	updated := callCollab[spaceCommentResult](t, s, "mu_space_comment", c)
	if updated.Event.Version != 1 || updated.Revision == first.Revision {
		t.Fatal(updated)
	}
	c.Revision = updated.Revision
	rejectSpace(t, s, "mu_space_comment", c)
	next := callCollab[spaceCommentResult](t, s, "mu_space_comment", spaceCommentInput{
		spaceVersion: c.spaceVersion, Body: "未交出的反馈", Quote: "码头", QuoteStart: 7,
	})
	v.Revision = next.Revision
	reopen := editInput{SpaceID: v.SpaceID}
	if r := callCollab[editResult](t, s, "mu_edit", reopen); len(r.Events) != 0 || r.Revision != v.Revision {
		t.Fatal(r)
	}
	reopen.Comments = []collab.CommentRef{{ID: c.ID}}
	rejectSpace(t, s, "mu_edit", reopen)
	reopen.Comments[0].Version = 1
	selected := callCollab[editResult](t, s, "mu_edit", reopen)
	if len(selected.Events) != 1 || selected.Events[0].Body != c.Body {
		t.Fatal(selected)
	}
	propose := reviewInput{SpaceID: d.SpaceID, Revision: v.Revision, Quote: "桥", Replacement: new("咖啡馆"), Summary: "改地点", Comments: reopen.Comments}
	review := callCollab[reviewResult](t, s, "mu_propose", propose)
	acc := callCollab[acceptResult](t, s, "mu_apply_proposal", applyInput{review.ProposalID, true})
	if !reflect.DeepEqual(acc.Settled, reopen.Comments) {
		t.Fatal(acc)
	}
	doc := callCollab[editResult](t, s, "mu_space_read", spaceReadInput{SpaceID: d.SpaceID})
	if len(doc.Events) != 3 || !doc.Events[0].Addressed || !doc.Events[1].OpenComment() || doc.Markdown != "🌦\r\n咖啡馆\n码头" {
		t.Fatal(doc)
	}
	if m, err := n.manifest(); err != nil || len(m.EventRevisions)+len(m.Notes) != 0 {
		t.Fatal(m, err)
	}
	pub := publishInput{v, "旅行/路线.md", true}
	rejectSpace(t, s, "mu_space_publish", pub)
	pub.Revision = acc.Revision
	for _, path := range []string{"bad/nested/note.md", "../outside.md", "invalid.txt"} {
		rejectSpace(t, s, "mu_space_publish", publishInput{pub.spaceVersion, path, true})
	}
	pub.Confirmed = false
	rejectSpace(t, s, "mu_space_publish", pub)
	pub.Confirmed = true
	saved := callCollab[publishResult](t, s, "mu_space_publish", pub)
	rejectSpace(t, s, "mu_space_publish", pub)
	if saved.Path != pub.Path || saved.Revision == acc.Revision {
		t.Fatal(saved)
	}
	callCollab[editResult](t, s, "mu_space_save", spaceSaveInput{pub.spaceVersion, "后续编辑"})
	note := callCollab[timelineResult](t, s, "get_timeline", pathInput{pub.Path})
	if note.Content != doc.Markdown || len(note.Events) != 0 || note.Revision != saved.Revision {
		t.Fatal(note)
	}
}

func TestSpaceReviewConcurrencyAndScope(t *testing.T) {
	_, client, s := collabServer(t)
	const path = "review.md"
	const markdown = "🌦\r\n桥桥\n未公开的段落"
	base := callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: path, Content: markdown})
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: new(markdown)})
	for _, test := range []reviewInput{
		{Path: client.Endpoint + "/app/#note=" + path, Revision: base.Revision},
		{SpaceID: d.SpaceID, Revision: d.Revision},
	} {
		test.Summary = "改地点"
		test.Quote = "桥"
		test.Replacement = new("老桥🌧")
		rejectSpace(t, s, "mu_propose", test)
		test.QuoteStart = 5
		p1 := callCollab[reviewResult](t, s, "mu_propose", test)
		test.Replacement = new("重复")
		overlap := callCollab[reviewResult](t, s, "mu_propose", test)
		test.QuoteStart = 6
		test.Replacement = new("")
		p2 := callCollab[reviewResult](t, s, "mu_propose", test)
		test.QuoteStart, test.Quote, test.Replacement, test.Content = 0, "", nil, new("全文")
		whole := callCollab[reviewResult](t, s, "mu_propose", test)
		rejectSpace(t, s, "mu_apply_proposal", map[string]any{"proposalId": p1.ProposalID, "confirmed": true, "after": "其他正文"})
		callCollab[acceptResult](t, s, "mu_apply_proposal", applyInput{p1.ProposalID, true})
		rejectSpace(t, s, "mu_apply_proposal", applyInput{overlap.ProposalID, true})
		rejectSpace(t, s, "mu_apply_proposal", applyInput{whole.ProposalID, true})
		result := callCollab[acceptResult](t, s, "mu_apply_proposal", applyInput{p2.ProposalID, true})
		view := viewInput{previewInput: previewInput{Path: test.Path}, SpaceID: test.SpaceID}
		got := callCollab[viewResult](t, s, "mu_view", view)
		if got.Markdown != "🌦\r\n老桥🌧\n未公开的段落" || got.Revision != result.Revision {
			t.Fatal(got)
		}
		test.Revision = result.Revision
		whole = callCollab[reviewResult](t, s, "mu_propose", test)
		callCollab[acceptResult](t, s, "mu_apply_proposal", applyInput{whole.ProposalID, true})
		if got := callCollab[viewResult](t, s, "mu_view", view); got.Markdown != "全文" {
			t.Fatal(got)
		}
	}
	if events := callCollab[eventList](t, s, "mu_activity", pathInput{path}); len(events.Events) != 3 {
		t.Fatal(events)
	}
}

func TestSpacePickerOnlyChecksChosenVersions(t *testing.T) {
	_, _, s := collabServer(t)
	const path = "notes.md"
	base := callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: path, Content: "原文\n未选段落"})
	c := callCollab[commentResult](t, s, "mu_comment", appCommentInput{Path: path, Revision: base.Revision, Body: "未交出的反馈", Quote: "原文", QuoteStart: 1})
	ref := &collab.CommentRef{ID: c.Event.ID, Version: c.Event.Version}
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: new("未公开的草稿")})
	in := pickerInput{Prompt: "选范围", Multiple: true, RequireTarget: true, Options: []optionInput{
		{ID: "draft", SpaceID: d.SpaceID}, {ID: "ref", Path: path, Comment: ref}, {ID: "passage", Path: path, Quote: "原文"},
	}}
	p := callCollab[pickerResult](t, s, "mu_select", in)
	callCollab[editResult](t, s, "mu_space_save", spaceSaveInput{spaceVersion{d.SpaceID, d.Revision}, "新草稿"})
	for _, fail := range []selectionInput{
		{p.SelectionID, []string{"draft"}, "draft"}, {p.SelectionID, nil, ""}, {p.SelectionID, []string{"ref", "ref"}, "ref"},
		{p.SelectionID, []string{"ref"}, "passage"}, {p.SelectionID, []string{"ref"}, ""}, {p.SelectionID, []string{"bad"}, "bad"},
	} {
		rejectSpace(t, s, "mu_confirm_selection", fail)
	}
	ok := selectionInput{p.SelectionID, []string{"passage", "ref"}, "passage"}
	for range 2 {
		got := callCollab[selectionResult](t, s, "mu_confirm_selection", ok)
		if got.TargetID != "passage" || !reflect.DeepEqual(got.Options, []option{p.Options[2], p.Options[1]}) {
			t.Fatal(got)
		}
	}
	user := callCollab[eventList](t, s, "mu_activity", pathInput{path})
	if len(user.Events) != 1 || !user.Events[0].OpenComment() {
		t.Fatal(user)
	}
	callCollab[commentResult](t, s, "mu_comment", appCommentInput{Path: path, Revision: base.Revision, ID: c.Event.ID, Body: "新反馈", Quote: "原文", QuoteStart: 1})
	rejectSpace(t, s, "mu_confirm_selection", ok)
	rejectSpace(t, s, "mu_select", in)
	in.Options = in.Options[2:]
	in.Multiple, in.RequireTarget = false, false
	single := callCollab[pickerResult](t, s, "mu_select", in)
	rejectSpace(t, s, "mu_confirm_selection", selectionInput{single.SelectionID, []string{"passage"}, "passage"})
	callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: path, Revision: base.Revision, Content: "新内容"})
	rejectSpace(t, s, "mu_confirm_selection", selectionInput{single.SelectionID, []string{"passage"}, ""})
}

func TestSpacePersistsAcrossRestarts(t *testing.T) {
	db := filepath.Join(t.TempDir(), "drafts.db")
	open := func(path string) *Notebook {
		n, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := open(db)
	d, err := n.editSpace(editInput{Markdown: new("一起创作")})
	if err != nil {
		t.Fatal(err)
	}
	if err = n.Close(); err != nil {
		t.Fatal(err)
	}
	second := open(db)
	defer second.Close()
	reopen := editInput{SpaceID: d.SpaceID, Revision: d.Revision}
	if got, err := second.editSpace(reopen); err != nil || !reflect.DeepEqual(d, got) {
		t.Fatal(got, err)
	}
	other := open(filepath.Join(t.TempDir(), "other.db"))
	defer other.Close()
	if _, err = other.editSpace(reopen); err == nil {
		t.Fatal("space crossed notebook boundary")
	}
}

func TestSpaceConcurrentSaves(t *testing.T) {
	_, _, s := collabServer(t)
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: new("旧稿")})
	v := spaceVersion{d.SpaceID, d.Revision}
	p := callCollab[reviewResult](t, s, "mu_propose", reviewInput{SpaceID: d.SpaceID, Revision: d.Revision, Summary: "修改", Quote: "旧", Replacement: new("新")})
	var wg sync.WaitGroup
	won := make(chan string, 2)
	for _, text := range []string{"手动一", "手动二"} {
		wg.Go(func() {
			r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "mu_space_save", Arguments: spaceSaveInput{v, text}})
			if err != nil {
				t.Error(err)
			} else if !r.IsError {
				won <- text
			}
		})
	}
	wg.Wait()
	if len(won) != 1 {
		t.Fatalf("%d concurrent saves succeeded", len(won))
	}
	got := callCollab[editResult](t, s, "mu_edit", editInput{SpaceID: d.SpaceID})
	if got.Markdown != <-won {
		t.Fatalf("lost winning write: %v", got)
	}
	// Restoring the exact old bytes cannot make a stale card valid again.
	restored := callCollab[editResult](t, s, "mu_space_save", spaceSaveInput{spaceVersion{d.SpaceID, got.Revision}, d.Markdown})
	if restored.Revision == d.Revision {
		t.Fatal("revision reused")
	}
	rejectSpace(t, s, "mu_apply_proposal", applyInput{p.ProposalID, true})
	rejectSpace(t, s, "mu_space_save", spaceSaveInput{v, "旧卡片"})
}

func TestSpaceFallbacksAndInvalidSources(t *testing.T) {
	_, _, s := collabServer(t)
	call := func(name string, in any, expected string) {
		t.Helper()
		r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil || r.IsError || len(r.Content) != 1 || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, expected) {
			t.Fatalf("missing %s text %q: %v %v", name, expected, r, err)
		}
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), "私密") {
			t.Fatalf("unrelated data in %s", name)
		}
	}
	call("mu_edit", editInput{Markdown: new("初稿")}, "space_id=")
	d := callCollab[editResult](t, s, "mu_edit", editInput{Markdown: new("公开\n私密")})
	call("mu_view", viewInput{previewInput: previewInput{Quote: "公开"}, SpaceID: d.SpaceID}, "公开")
	call("mu_propose", reviewInput{SpaceID: d.SpaceID, Revision: d.Revision, Summary: "改写", Quote: "公开", Replacement: new("引用")}, "- 公开\n+ 引用")
	call("mu_select", pickerInput{Prompt: "范围", Options: []optionInput{{SpaceID: d.SpaceID, ID: "a"}}}, "Choose one ID")
	for _, in := range []map[string]any{
		{}, {"markdown": "x", "space_id": d.SpaceID}, {"path": "x.md"}, {"space_id": "unknown"}, {"markdown": strings.Repeat("x", previewLimit+1)}, {"markdown": "x", "display_mode": "window"},
	} {
		rejectSpace(t, s, "mu_edit", in)
	}
	rejectSpace(t, s, "mu_view", map[string]any{"space_id": d.SpaceID, "path": "x.md"})
	rejectSpace(t, s, "mu_view", map[string]any{"space_id": d.SpaceID, "quote": "公开", "quote_start": 2})
	rejectSpace(t, s, "mu_view", map[string]any{"space_id": d.SpaceID, "revision": "stale"})
	rejectSpace(t, s, "mu_propose", reviewInput{SpaceID: d.SpaceID, Revision: d.Revision, Path: "x.md", Content: new("x"), Summary: "rewrite"})
	rejectSpace(t, s, "mu_select", pickerInput{Prompt: "?", Options: []optionInput{{ID: "a", SpaceID: d.SpaceID}, {ID: "a", SpaceID: d.SpaceID}}})
	rejectSpace(t, s, "mu_select", pickerInput{Prompt: "?", Options: []optionInput{{ID: "a", SpaceID: d.SpaceID, Quote: "公开", QuoteStart: 4}}})
	rejectSpace(t, s, "mu_select", pickerInput{Prompt: "?", Options: []optionInput{{ID: "a", SpaceID: d.SpaceID, Revision: "old"}}})
}

func TestSpaceCardRetention(t *testing.T) {
	n, _, _ := collabServer(t)
	err := n.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(reviews)
		var ids []string
		for i := range cardLimit + 1 {
			id, err := rememberCard(b, i)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		var v int
		if recallCard(b, ids[0], &v) == nil {
			t.Error("expired proposal still usable")
		}
		for _, i := range []int{1, cardLimit} {
			if err := recallCard(b, ids[i], &v); err != nil || v != i {
				t.Errorf("missing current card %d: %d %v", i, v, err)
			}
			if err := recallCard(tx.Bucket(selections), ids[i], &v); err == nil {
				t.Error("proposal accepted as a picker")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
