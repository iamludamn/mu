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
	if ev.Kind != collab.KindUpdate || ev.Author != collab.AuthorAgent {
		return
	}
	p := a.page
	p.inputMethod.UnmarkText()
	p.closeSlash()
	p.cell = nil
	a.comment = selectionComment{}
	refocus := p.state.Focused() || a.diff.refocus
	a.diffEventID = ev.ID
	a.setFrozenDiff(ev.ID)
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
	a.setFrozenDiff("")
	a.diff = diffReview{}
}

func (a *App) jumpDiff(delta int) {
	d := &a.diff
	next := max(0, min(d.count-1, d.index+delta))
	if next != d.index {
		d.index, d.jump = next, true
	}
}

func (a *App) canUndoDiff() bool {
	for i := len(a.events) - 1; i >= 0; i-- {
		if ev := a.events[i]; ev.Kind == collab.KindUpdate && ev.Author == collab.AuthorAgent {
			return ev.ID == a.diffEventID && !ev.Reverted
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
	event := d.event
	target := event.After
	undo := a.canUndoDiff()
	if undo {
		target = event.Before
	}
	if target != a.text {
		buffer := a.page.inputMethod.stored
		buffer.Edit(editor.Edit{Start: 0, End: buffer.Snapshot().Len(), Text: target})
		a.page.state.Select(0, 0)
	}
	if err := a.Flush(); err != nil {
		a.report(err)
		return
	}
	if undo || event.Reverted {
		if err := a.cloud.timelines.SetReverted(a.current, event.ID, undo); err != nil {
			a.report(err)
			return
		}
	}
	a.refreshEvents()
	a.requestCloudSync()
	a.closeDiff()
}

func (a *App) diffWorkspace(c *ui.Context, content viewport) {
	d := &a.diff
	inset := max(float32(18), min(48, content.width*.03))
	ui.Column(c.Key("diff-review")).Label("改动审阅").FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Background(ui.Hex("#FAFAFA")).BorderWidth(0, 0, 1, 0).BorderColor(theme.Hairline).Children(func() {
			for i, title := range []string{"原文", "新版"} {
				if hasUpdateSnapshot(d.event) && (i == 0 && d.event.Before == "" || i == 1 && d.event.After == "") {
					title += " · 空文档"
				}
				ui.Column(c).WidthPercent(50).Padding(9, 0, 9, inset).Children(func() {
					ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(collabMuted)
				})
			}
		})
		ui.Scroll(c.Key("diff-scroll")).TrackScroll(&d.scroll).Scrollbars(false).
			FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Padding(16, 0, 82, 0).Children(func() {
				index := 0
				for i, block := range d.blocks {
					active := block.common == "" && index == d.index
					row := ui.Row(c.Key(i)).FillWidth().AlignItems(ui.Stretch)
					if active && d.jump {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart, Animation: &sheetSlide})
					}
					row.Children(func() {
						left, right := block.before, block.after
						if block.common != "" {
							left = []string{block.common}
							right = left
						}
						diffCell(c, left, inset, false, block.common == "", active)
						diffCell(c, right, inset, true, block.common == "", active)
					})
					if block.common == "" {
						index++
					}
				}
			})
		})
		a.diffControls(c)
	})
	d.jump = false
}

func diffCell(c *ui.Context, texts []string, inset float32, after, changed, active bool) {
	cell := ui.Column(c).WidthPercent(50).MinWidth(0).Gap(14).Padding(8, inset/2, 8, inset)
	mark, ink, fill := "−", ui.Hex("#626B76"), ui.Hex("#F0F1F3")
	if after {
		mark, ink, fill = "+", ui.Hex("#36679A"), ui.Hex("#E6F0FB")
	}
	marked := changed && len(texts) > 0
	if marked {
		cell.Background(fill)
	}
	cell.Children(func() {
		if after && !marked {
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(1).Background(theme.Hairline)
		}
		if marked {
			width, rail := float32(1), ink.Alpha(.58)
			if active {
				width, rail = 2, ink
			}
			ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(width).Background(rail)
			ui.Text(c, mark).Absolute().Left((inset - 10) / 2).Top(8).FontSize(14).LineHeight(theme.Leading).TextColor(ink)
		}
		for _, text := range texts {
			ui.Text(c, text).Font(theme.ProseFont).FontSize(theme.BodySize).LineHeight(theme.Leading).
				TextColor(collabInk).FillWidth().MinWidth(0)
		}
	})
}

func (a *App) diffControls(c *ui.Context) {
	d := &a.diff
	counter := fmt.Sprintf("%d / %d", min(d.count, d.index+1), d.count)
	if d.count == 0 {
		counter = "无改动"
	}
	if !hasUpdateSnapshot(d.event) {
		counter = "快照不可用"
	}
	action := "恢复到此版"
	if a.canUndoDiff() {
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
		ui.ButtonBase(c.Key("restore")).Label(action).Disabled(!hasUpdateSnapshot(d.event)).KeepFocus().Cursor(ui.CursorPointer).
			Height(height).Padding(0, 10).Radius(999).Background(collabInk).
			OnClick(a.restoreDiff).Children(func() {
			ui.Text(c, action).FontSize(12).FontWeight(500).TextColor(ui.Hex("#FFFFFF"))
		})
	})
}
