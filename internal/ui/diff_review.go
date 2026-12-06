package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	diff3 "github.com/epiclabs-io/diff3"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/theme"
)

type diffBlock struct {
	common        string
	before, after []string
}

func markdownBlocks(text string) []string {
	doc := parser.New(parser.GFM | parser.ExtFootnotes)
	doc.Set(text)
	blocks := make([]string, 0)
	for i := 1; i < doc.Len(); {
		b := doc.Block(i)
		start := strings.LastIndexByte(text[:b.Start], '\n') + 1
		end := len(text)
		if eol := strings.IndexByte(text[b.End:], '\n'); eol >= 0 {
			end = b.End + eol
		}
		if source := text[start:end]; strings.TrimSpace(source) != "" {
			blocks = append(blocks, source)
		}
		i = b.Next
	}
	return blocks
}

func diffBlocks(before, after string) []diffBlock {
	var blocks []diffBlock
	hasChanges := false
	for _, run := range diff3.DiffComm(markdownBlocks(before), markdownBlocks(after)) {
		for _, text := range run.Common {
			blocks = append(blocks, diffBlock{common: text})
		}
		if len(run.File1)+len(run.File2) > 0 {
			hasChanges = true
			blocks = append(blocks, diffBlock{before: run.File1, after: run.File2})
		}
	}
	if !hasChanges && before != after {
		return []diffBlock{{before: []string{before}, after: []string{after}}}
	}
	return blocks
}

type diffReview struct {
	event        collab.Event
	blocks       []diffBlock
	count, index int
	jump         bool
	refocus      bool
	scroll       ui.ScrollState
	// A disk write can succeed before its timeline record. Keep this review
	// available to finish the same operation if recording fails.
	restorePending bool
}

func hasUpdateSnapshot(ev collab.Event) bool {
	// Milestone 1 prunes old snapshots by clearing both fields. An empty
	// snapshot on just one side is also a valid create or remove operation.
	return ev.Before != "" || ev.After != ""
}

func (a *App) openDiff(ev collab.Event) {
	if ev.ID == a.diffEventID {
		a.closeDiff()
		return
	}
	if ev.Kind != collab.KindUpdate {
		return
	}
	p := a.page
	p.inputMethod.UnmarkText()
	p.closeSlash()
	p.cell = nil
	a.comment = selectionComment{}
	refocus := p.state.Focused() || a.diff.refocus
	a.diffEventID = ev.ID
	a.diff = diffReview{event: ev, blocks: diffBlocks(ev.Before, ev.After), jump: true, refocus: refocus}
	for _, b := range a.diff.blocks {
		if b.common == "" {
			a.diff.count++
		}
	}
}

func (a *App) closeDiff() {
	if a.diffEventID == "" {
		return
	}
	a.focusEditor = a.diff.refocus && !a.layout.touch
	a.diffEventID = ""
	a.diff = diffReview{}
}

func (a *App) jumpDiff(delta int) {
	d := &a.diff
	next := max(0, min(d.count-1, d.index+delta))
	if next != d.index {
		d.index, d.jump = next, true
	}
}

func (a *App) viewingLatestUpdate() bool {
	for i := len(a.events) - 1; i >= 0; i-- {
		if a.events[i].Kind == collab.KindUpdate {
			return a.events[i].ID == a.diffEventID
		}
	}
	return false
}

func (a *App) restoreDiff() {
	d := &a.diff
	if d.event.ID == "" || !hasUpdateSnapshot(d.event) || a.cloud.timelines == nil {
		return
	}
	if err := a.FinishEditing(); err != nil {
		a.report(err)
		return
	}
	if !d.restorePending {
		event := d.event
		target, summary := event.After, "恢复了 "+event.CreatedAt.Local().Format("15:04")+" 的内容"
		if a.viewingLatestUpdate() {
			target, summary = event.Before, "撤销了上一次改动"
		}
		saved, err := a.draft.ReplaceWithSummary(target, summary)
		if saved && target != a.text {
			buffer := a.page.inputMethod.stored
			buffer.Edit(editor.Edit{Start: 0, End: buffer.Snapshot().Len(), Text: target})
			a.page.state.Select(0, 0)
			a.edited()
		}
		if err != nil {
			d.restorePending = saved
			a.report(err)
			return
		}
	}
	a.state()
	a.refreshEvents()
	a.requestCloudSync()
	a.closeDiff()
}

func (a *App) diffWorkspace(c *ui.Context, content viewport) {
	d := &a.diff
	gutter := content.noteGutter()
	measure := max(1, min(content.noteMeasure(), content.width-2*gutter))
	ui.Column(c.Key("diff-review")).Label("改动审阅").FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c.Key("diff-scroll")).TrackScroll(&d.scroll).Scrollbars(false).
			FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(28, gutter, 82, gutter).Children(func() {
				ui.Column(c).Width(measure).Gap(16).Children(func() {
					index := 0
					for i, block := range d.blocks {
						if block.common != "" {
							diffText(c.Key(i), block.common, collabInk).Opacity(.28)
							continue
						}
						a.diffHunk(c.Key(i), block, index)
						index++
					}
				})
			})
		})
		a.diffControls(c)
	})
	d.jump = false
}

func diffText(c *ui.Context, text string, ink ui.Color) ui.Element {
	return ui.Text(c, text).Font(theme.ProseFont).FontSize(theme.BodySize).LineHeight(theme.Leading).
		TextColor(ink).FillWidth().MinWidth(0)
}

func (a *App) diffHunk(c *ui.Context, block diffBlock, index int) {
	active := index == a.diff.index
	rail := ui.RGBA(24, 24, 27, 36)
	if active {
		rail = collabInk
	}
	hunk := ui.Column(c).FillWidth().Gap(8).Padding(0, 0, 0, 14).
		BorderWidth(0, 0, 0, 2).BorderColor(rail)
	if active && a.diff.jump {
		hunk.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &sheetSlide})
	}
	hunk.Children(func() {
		for _, text := range block.before {
			diffText(c, text, ui.Hex("#9C9DA3")).Strikethrough()
		}
		for _, text := range block.after {
			diffText(c, text, collabInk)
		}
	})
}

func (a *App) diffControls(c *ui.Context) {
	d := &a.diff
	counter := fmt.Sprintf("%d / %d", min(d.count, d.index+1), d.count)
	action := "恢复到此版"
	if a.viewingLatestUpdate() {
		action = "撤销此次改动"
	}
	height := a.layout.target(28)
	ui.Row(c.Key("diff-controls")).Attach(ui.AnchorBottom, ui.AnchorBottom).Margin(0, 0, 16, 0).
		ZIndex(4).AlignItems(ui.Center).Padding(4, 5, 4, 10).Gap(3).Radius(999).
		Background(ui.Hex("#FFFFFF")).Border(1, theme.Hairline).
		Shadow(0, 3, 12, 0, collabInk.Alpha(.10)).Children(func() {
		ui.Text(c, counter).FontSize(11).FontWeight(500).TextColor(collabMuted).SingleLine()
		button := func(key, label string, disabled bool, run func()) {
			quietButton(c.Key(key), label).Height(height).MinWidth(height).KeepFocus().Disabled(disabled).
				OnClick(run).Children(func() { ui.Text(c, label).FontSize(13).TextColor(collabInk) })
		}
		button("previous-hunk", "∧", d.index == 0, func() { a.jumpDiff(-1) })
		button("next-hunk", "∨", d.index+1 >= d.count, func() { a.jumpDiff(1) })
		button("close-diff", "关闭", false, a.closeDiff)
		ui.ButtonBase(c.Key("restore")).Label(action).KeepFocus().Cursor(ui.CursorPointer).
			Height(height).Padding(0, 10).Radius(999).Background(collabInk).
			OnClick(a.restoreDiff).Children(func() {
			ui.Text(c, action).FontSize(12).FontWeight(500).TextColor(ui.Hex("#FFFFFF"))
		})
	})
}
