package ui

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/theme"
)

var commentHighlightColor = ui.RGBA(251, 222, 108, 107)

type selectionComment struct {
	open, focus bool
	selection   editor.Selection
	quote, body string
	hidden      bool
}

func (a *App) canComment() bool {
	return a.cloud.timelines != nil && a.page != nil && a.diffEventID == "" &&
		a.page.inputMethod.marked == nil && a.page.cell == nil && !a.page.state.Selection().Empty()
}

func (a *App) dismissCommentTrigger() bool {
	d := &a.comment
	if d.open || d.hidden || !a.canComment() {
		return false
	}
	d.selection, d.hidden = a.page.state.Selection(), true
	return true
}

func (a *App) beginComment() {
	if !a.canComment() || a.comment.open {
		return
	}
	p := a.page
	sel := p.state.Selection()
	quote := p.inputMethod.text()[sel.Start():sel.End()]
	if strings.TrimSpace(quote) == "" {
		return
	}
	p.closeSlash()
	a.comment = selectionComment{open: true, focus: true, selection: sel, quote: quote}
}

func (a *App) submitComment() {
	d := &a.comment
	body := strings.TrimSpace(d.body)
	if !d.open || body == "" {
		return
	}
	if err := a.FinishEditing(); err != nil {
		a.report(err)
		return
	}
	_, err := a.cloud.timelines.Append(a.current, collab.New(collab.Event{
		Kind: collab.KindComment, Author: collab.AuthorUser, Quote: d.quote, Body: body,
	}))
	if err != nil {
		a.report(err)
		return
	}
	d.open, d.hidden = false, true
	a.focusEditor = !a.layout.touch
	a.refreshEvents()
	a.requestCloudSync()
}

func (a *App) commentOverlay(c *ui.Context, writing ui.Element) {
	d := &a.comment
	if !a.canComment() {
		*d = selectionComment{}
		return
	}
	p := a.page
	sel := p.state.Selection()
	if !d.open && d.selection != sel {
		*d = selectionComment{selection: sel}
	}
	if d.hidden || a.dialog.open || a.picker || (a.layout.slideOver() && (a.sidebarOpen || a.collabOpen)) {
		return
	}
	bounds := writing.Bounds()
	if bounds.W <= 0 || bounds.H <= 0 {
		c.Invalidate()
		return
	}
	start, startOK := p.state.Rect(sel.Start())
	end, endOK := p.state.Rect(sel.End())
	visible := func(r ui.Rect) bool { return r.Y+r.H > 0 && r.Y < bounds.H }
	if !startOK || !visible(start) {
		if !d.open && (!endOK || !visible(end)) {
			return
		}
		start = end
	}
	center := start.X
	if startOK && endOK && start.Y == end.Y {
		center = (start.X + end.X) / 2
	}
	size := a.layout.target(26)
	pillWidth := a.layout.target(48)
	top := max(2, start.Y-size-5)
	if top == 2 {
		top = min(bounds.H-size-2, start.Y+start.H+5)
	}
	if !d.open {
		b := quietButton(c.Key("selection-comment"), "评论").KeepFocus().Absolute().
			Left(max(0, min(center-pillWidth/2, bounds.W-pillWidth))).Top(max(0, top)).
			Size(pillWidth, size).ZIndex(3).Radius(999).Background(ui.Hex("#FFFFFF")).
			Border(1, theme.Hairline).Shadow(0, 2, 8, 0, collabInk.Alpha(.12))
		b.Children(func() {
			ui.Text(c, "评论").FontSize(12).TextColor(collabInk)
		}).OnClick(a.beginComment)
		if b.PressedOutside() {
			d.hidden = true
		}
		return
	}

	panelWidth := min(280, bounds.W)
	height := a.layout.target(32)
	if start.Y >= height+5 {
		top = start.Y - height - 5
	}
	x := max(0, min(center-panelWidth/2, bounds.W-panelWidth))
	anchor := ui.Box(c.Key("comment-anchor")).Absolute().Left(x).
		Top(max(0, min(top, bounds.H-height))).Size(1, 1).IgnoreInput(true)
	panel := ui.PopoverBase(c.Key("comment-popover"), anchor, &d.open, func(panel ui.Element) {
		panel.Row().AttachTo(anchor, ui.AnchorTopStart, ui.AnchorTopStart).
			Label("评论").Width(panelWidth).Height(height).Padding(2, 4, 2, 7).Gap(3).
			AlignItems(ui.Center).Radius(8).Background(ui.Hex("#FFFFFF")).
			Border(1, theme.Hairline).Shadow(0, 3, 12, 0, collabInk.Alpha(.12))
		input := ui.TextInputBase(c.Key("comment-body"), &d.body).Label("写下评论").
			Placeholder("写下评论，回车发送…").FontSize(12).MinWidth(0).Grow(1).
			FillHeight().OnSubmit(a.submitComment)
		if d.focus {
			input.Focus()
			d.focus = false
		}
		quietButton(c.Key("comment-send"), "发送").KeepFocus().Height(height-6).Padding(0, 6).
			Disabled(strings.TrimSpace(d.body) == "").OnClick(a.submitComment).Children(func() {
			ui.Text(c, "发送").FontSize(12).TextColor(collabInk)
		})
	})
	if panel.Dismissed() {
		d.hidden = true
	}
}

func (a *App) locateComment(quote string) {
	a.closeDiff()
	p := a.page
	p.inputMethod.UnmarkText()
	at := strings.Index(p.inputMethod.text(), quote)
	if at < 0 {
		return
	}
	p.commentPulse, p.commentPulseUntil = quote, time.Now().Add(950*time.Millisecond)
	p.scrollTo(p.state.Buffer.Pos(at).Line)
}

func (a *App) commentHighlights(c *ui.Context) {
	p := a.page
	text := p.inputMethod.text()
	backgrounds := p.state.TextBackgrounds[:0]
	p.quoteHighlights = p.quoteHighlights[:0]
	seen := make(map[string]bool)
	add := func(quote string) {
		if seen[quote] {
			return
		}
		seen[quote] = true
		start := strings.Index(text, quote)
		if start < 0 {
			return
		}
		end := start + len(quote)
		if len(p.inputMethod.quotePads) == 0 {
			backgrounds = append(backgrounds, editor.TextBackground{Start: start, End: end, Color: commentHighlightColor})
			return
		}
		snapshot := p.state.Buffer.Snapshot()
		first, last := snapshot.LineOf(start), snapshot.LineOf(end)
		for line := first; line <= last; line++ {
			a, z := max(start, snapshot.LineStart(line)), min(end, snapshot.LineEnd(line))
			if a >= z {
				continue
			}
			bg := editor.TextBackground{Start: a, End: z, Color: commentHighlightColor}
			if len(p.inputMethod.quotePads[line]) != 0 {
				// MyGo fills a continuous display range, including interior inlays.
				// Centered rows need separate fills on either side of their padding.
				p.quoteHighlights = append(p.quoteHighlights, bg)
			} else {
				backgrounds = append(backgrounds, bg)
			}
		}
	}
	for _, ev := range a.events {
		if ev.Kind == collab.KindComment && ev.Author == collab.AuthorUser && !ev.Addressed && ev.Quote != "" {
			add(ev.Quote)
		}
	}
	if remaining := time.Until(p.commentPulseUntil); p.commentPulse != "" && remaining > 0 {
		add(p.commentPulse)
		c.After(remaining)
	}
	p.state.TextBackgrounds = backgrounds
}
