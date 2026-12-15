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
	discovery, err := s.Discover(t.Context(), nil)
	if err != nil || !strings.Contains(discovery.Instructions, "Ask User") {
		t.Fatalf("missing host choice guidance: %v %v", discovery, err)
	}
	public := map[string]bool{"mu_edit": true, "mu_view": true, "mu_propose": true}
	private := map[string]bool{"mu_space_read": true, "mu_space_save": true, "mu_space_comment": true, "mu_apply_proposal": true}
	bundled := previewHTML() != ""
	for _, tool := range tools {
		ui, _ := tool.Meta["ui"].(map[string]any)
		if tool.Name == "list_notes" && !strings.Contains(tool.Description, "Ask User") {
			t.Fatal("missing host choice guidance on note discovery")
		}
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
	// The next agent turn receives the submitted version, never a stale
	// tool snapshot or an implicit write to an existing note.
	sent := map[string]any{"space_id": d.SpaceID, "revision": d.Revision}
	if got := callCollab[editResult](t, s, "mu_edit", sent); got.Markdown != markdown || got.Revision != d.Revision || len(got.Events) != 0 {
		t.Fatalf("wrong submission: %+v", got)
	}
	rejectSpace(t, s, "mu_edit", editInput{SpaceID: d.SpaceID, Revision: create.Revision})
	rejectSpace(t, s, "mu_space_save", map[string]any{"spaceId": d.SpaceID, "revision": d.Revision, "markdown": "wrong target", "path": "note.md"})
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

func TestSpaceCommentHandoff(t *testing.T) {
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
	// A reader can send the edited document and one selected comment.
	submitted := callCollab[editResult](t, s, "mu_space_save", spaceSaveInput{v, original + "。"})
	v.Revision = submitted.Revision
	reopen := editInput{SpaceID: v.SpaceID, Revision: v.Revision}
	if r := callCollab[editResult](t, s, "mu_edit", reopen); len(r.Events) != 0 || r.Revision != v.Revision {
		t.Fatal(r)
	}
	reopen.Comments = []collab.CommentRef{{ID: c.ID}}
	rejectSpace(t, s, "mu_edit", reopen)
	reopen.Comments[0].Version = 1
	selected := callCollab[editResult](t, s, "mu_edit", reopen)
	if selected.Markdown != original+"。" || len(selected.Events) != 1 || selected.Events[0].Body != c.Body {
		t.Fatal(selected)
	}
	propose := reviewInput{SpaceID: d.SpaceID, Revision: v.Revision, Quote: "桥", Replacement: new("咖啡馆"), Summary: "改地点", Comments: reopen.Comments}
	review := callCollab[reviewResult](t, s, "mu_propose", propose)
	acc := callCollab[acceptResult](t, s, "mu_apply_proposal", applyInput{review.ProposalID, true})
	if !reflect.DeepEqual(acc.Settled, reopen.Comments) {
		t.Fatal(acc)
	}
	doc := callCollab[editResult](t, s, "mu_space_read", spaceReadInput{SpaceID: d.SpaceID})
	if len(doc.Events) != 3 || !doc.Events[0].Addressed || !doc.Events[1].OpenComment() || doc.Markdown != "🌦\r\n咖啡馆\n码头。" {
		t.Fatal(doc)
	}
	if m, err := n.manifest(); err != nil || len(m.EventRevisions)+len(m.Notes) != 0 {
		t.Fatal(m, err)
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

func TestSpaceConcurrentSubmissions(t *testing.T) {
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
		t.Fatalf("%d concurrent submissions succeeded", len(won))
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
	for _, in := range []map[string]any{
		{}, {"markdown": "x", "space_id": d.SpaceID}, {"path": "x.md"}, {"space_id": "unknown"}, {"markdown": strings.Repeat("x", previewLimit+1)}, {"markdown": "x", "display_mode": "window"},
	} {
		rejectSpace(t, s, "mu_edit", in)
	}
	rejectSpace(t, s, "mu_view", map[string]any{"space_id": d.SpaceID, "path": "x.md"})
	rejectSpace(t, s, "mu_view", map[string]any{"space_id": d.SpaceID, "quote": "公开", "quote_start": 2})
	rejectSpace(t, s, "mu_view", map[string]any{"space_id": d.SpaceID, "revision": "stale"})
	rejectSpace(t, s, "mu_propose", reviewInput{SpaceID: d.SpaceID, Revision: d.Revision, Path: "x.md", Content: new("x"), Summary: "rewrite"})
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
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
