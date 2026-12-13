package ui

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/theme"
)

const (
	collabWidth = 256
	collabLabel = "事件流"
)

var (
	collabIcon  = glyph(`<rect x="3.5" y="5" width="17" height="14" rx="2"/><path d="M14 5v14"/>`)
	collabInk   = ui.Hex("#1E1E1E")
	collabMuted = ui.Hex("#686868")
	sheetSlide  = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}
)

type timelineDraft struct {
	original         collab.Event
	body             string
	focus, composing bool
}

type collaborationView struct {
	editing    *timelineDraft
	collabOpen bool
	edgeDrag   struct {
		active                   bool
		start, initial, progress float32
	}
	events        []collab.Event
	commentsByID  map[string]*collab.Event
	eventPath     string
	eventRevision uint64
	agentSeen     map[string]map[string]bool
	unreadAgent   bool
	streamScroll  ui.ScrollState
	comment       selectionComment
	diffEventID   string
	diff          diffReview
}

func (a *App) refreshEvents() {
	timelines := a.cloud.timelines
	if timelines == nil || a.current == "" {
		a.events, a.eventPath, a.unreadAgent = nil, "", false
		return
	}
	revision := timelines.Revision()
	if a.eventPath != a.current || a.eventRevision != revision {
		events, err := timelines.Events(a.current)
		if err != nil {
			a.report(err)
			return
		}
		collab.FormatReplies(events)
		events = slices.DeleteFunc(events, func(ev collab.Event) bool {
			return !(ev.Kind == collab.KindComment && (ev.Author == collab.AuthorUser || ev.Author == collab.AuthorAgent) ||
				ev.Kind == collab.KindUpdate && ev.Author == collab.AuthorAgent)
		})
		if a.editing == nil && a.collabOpen && a.eventPath == a.current && len(events) > len(a.events) &&
			a.streamScroll.Y >= a.streamScroll.MaxY-1 {
			a.streamScroll.Y = math.MaxFloat32
		}
		a.commentsByID = make(map[string]*collab.Event)
		for i := range events {
			if events[i].Kind == collab.KindComment && events[i].Author == collab.AuthorUser {
				a.commentsByID[events[i].ID] = &events[i]
			}
		}
		if a.editing != nil && a.commentsByID[a.editing.original.ID] == nil {
			a.editing = nil
		}
		a.events, a.eventPath, a.eventRevision = events, a.current, revision
	} else if !a.collabOpen && a.agentSeen[a.current] != nil {
		return
	}

	seen := a.agentSeen[a.current]
	mark := a.collabOpen && !a.home || seen == nil
	if seen == nil {
		seen = make(map[string]bool)
		if a.agentSeen == nil {
			a.agentSeen = make(map[string]map[string]bool)
		}
		a.agentSeen[a.current] = seen
	}
	a.unreadAgent = false
	for _, ev := range a.events {
		if ev.Author != collab.AuthorAgent {
			continue
		}
		if mark {
			seen[ev.ID] = true
		} else if !seen[ev.ID] {
			a.unreadAgent = true
		}
	}
}

func (a *App) toggleCollab() { a.setCollabOpen(!a.collabOpen) }

func (a *App) setCollabOpen(open bool) {
	wasOpen := a.collabOpen
	a.collabOpen = open
	a.edgeDrag.active = false
	if open {
		a.sidebarOpen, a.picker = false, false
		if !wasOpen {
			a.streamScroll.Y = math.MaxFloat32
		}
		a.comment = selectionComment{}
		a.refreshEvents()
	} else {
		a.editing = nil
		a.closeDiff()
	}
}

func (a *App) clearCollaboration() {
	a.setCollabOpen(false)
	a.comment = selectionComment{}
}

func (a *App) collabToggle(c *ui.Context, size, scale float32) {
	b := quietButton(c.Key("toggle-timeline"), collabLabel).Size(size, size).
		Children(func() { icon(c, collabIcon, 15*scale, c.Theme().TextMuted) }).
		KeepFocus().Expanded(a.collabOpen).
		Tooltip(collabLabel+" ("+shortcut("\\")+")").
		KeyShortcuts(commandKey(), ui.KeyBackslash).OnClick(a.toggleCollab)
	if !a.collabOpen && a.unreadAgent {
		b.DrawOver(func(p *ui.Painter, r ui.Rect) {
			const dot = 5
			p.Fill(ui.Rect{X: r.X + r.W - 7, Y: r.Y + 2, W: dot, H: dot}, collabMuted, dot/2.0)
		})
	}
}

func (a *App) collabEdge(c *ui.Context, right, top, width, progress float32) {
	const grip = 11
	left := right - grip
	edge := ui.Box(c.Key("timeline-edge")).Absolute().Left(left).Top(top).Bottom(sheetInset).
		Width(grip).ZIndex(5).Cursor(ui.CursorResizeEW)
	edge.HandleInput(func(ev ui.InputEvent) bool {
		x := left + ev.X
		drag := &a.edgeDrag
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			drag.active, drag.start, drag.initial, drag.progress = true, x, progress, progress
		case ui.InputPointerMove:
			if !drag.active {
				return false
			}
			drag.progress = min(1, max(0, drag.initial+(drag.start-x)/width))
			if drag.progress > 0 {
				a.sidebarOpen = false
			}
		case ui.InputPointerUp:
			if !drag.active {
				return false
			}
			open := a.collabOpen
			if !ev.Canceled {
				delta := drag.start - x
				if delta > 42 {
					open = true
				} else if delta < -42 {
					open = false
				}
			}
			a.setCollabOpen(open)
		default:
			return false
		}
		return true
	})
}

func (a *App) streamOverlayTop(c *ui.Context) float32 {
	return max(sheetInset+max(34, a.layout.target(26)+8), c.TitleBar().Height)
}

func (a *App) eventStream(c *ui.Context, width, progress float32, overlay bool) {
	bar := c.TitleBar()
	top, header := float32(0), max(42, bar.Height, bar.Bottom)
	if overlay {
		top, header = a.streamOverlayTop(c), 0
	}
	interactive := a.collabOpen && (!overlay || a.diffEventID == "")
	panel := ui.Column(c.Key("event-stream")).Label(collabLabel).
		Absolute().Right(-(1 - progress) * width).Top(top).Bottom(0).Width(width).
		Opacity(progress).IgnoreInput(!interactive).AccessHidden(!interactive).
		Background(theme.Shell)
	if overlay {
		panel.ZIndex(6)
	}
	panel.Children(func() {
		if header > 0 {
			ui.Box(c).Height(header).Shrink(0).DragWindow()
		}
		ui.Scroll(c).TrackScroll(&a.streamScroll).Scrollbars(false).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(8, 18, 24, 18).Gap(24).Children(func() {
				if len(a.events) == 0 {
					ui.Text(c, "划词即可添加评论").FontSize(12).TextColor(collabMuted)
				}
				for _, ev := range a.events {
					a.streamEvent(c, ev)
				}
			})
		})
	})
}

func (a *App) streamEvent(c *ui.Context, ev collab.Event) {
	active := a.diffEventID == ev.ID
	stamp, stampInk := ev.CreatedAt.Local().Format("15:04"), collabMuted
	opacity := float32(1)
	if a.diffEventID != "" && !active {
		opacity = .38
	}
	if ev.Reverted {
		stamp += " · 已撤销"
		if active {
			stampInk = collabInk
		}
	} else if active {
		stamp, stampInk = stamp+" · 正在查看改动", collabInk
	} else if ev.Kind == collab.KindUpdate {
		stamp += " · 查看改动 →"
	}

	var item ui.Element
	if ev.Kind == collab.KindUpdate {
		item = ui.ButtonBase(c.Key(ev.ID)).Label(ev.Summary).KeepFocus().
			Cursor(ui.CursorPointer).Background(ui.Transparent).Column().AlignItems(ui.Stretch).
			OnClick(func() { a.openDiff(ev) })
	} else {
		item = ui.Column(c.Key(ev.ID))
	}
	item.FillWidth().MinWidth(0).Gap(3).Opacity(opacity).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, stamp).FontSize(10.5).FontWeight(500).TextColor(stampInk).Grow(1)
			if ev.Addressed {
				ui.Text(c, "已处理").FontSize(11).TextColor(collabMuted)
			} else if len(ev.Settles) > 0 {
				ui.Text(c, "已处理 "+strconv.Itoa(len(ev.Settles))+" 条评论").FontSize(11).TextColor(collabMuted)
			}
			if ev.OpenComment() && a.editing == nil {
				quietButton(c.Key("edit"), "编辑").KeepFocus().Padding(2, 4).OnClick(func() {
					a.closeDiff()
					a.comment = selectionComment{}
					a.editing = &timelineDraft{original: ev, body: ev.Body, focus: true}
				}).Children(func() { ui.Text(c, "编辑").FontSize(11.5).TextColor(collabMuted) })
			}
		})
		switch ev.Kind {
		case collab.KindUpdate:
			ink, weight := ui.Hex("#3D3D3D"), 400
			if active {
				ink, weight = collabInk, 500
			}
			ui.Text(c, ev.Summary).FontSize(12.5).FontWeight(weight).TextColor(ink).MinWidth(0)
		case collab.KindComment:
			ink := ui.Hex("#4D4D4D")
			target := ev
			parentID := ev.ReplyTo
			if len(ev.Settles) == 1 {
				parentID = ev.Settles[0].ID
			}
			if ev.Author == collab.AuthorUser {
				ink = collabInk
			} else if parent := a.commentsByID[parentID]; parent != nil {
				target = *parent
			}
			linked := target.Author == collab.AuthorUser && target.Quote != ""
			if linked {
				quote := "「" + target.Quote + "」"
				ui.ButtonBase(c.Key("quote")).Label(quote).KeepFocus().Background(ui.Transparent).
					Cursor(ui.CursorPointer).FillWidth().MinWidth(0).AlignItems(ui.Start).Justify(ui.Start).
					Children(func() {
						ui.Text(c, quote).FontSize(12.5).TextColor(collabMuted).SingleLine().MinWidth(0)
					}).OnClick(func() { a.locateComment(target) })
			}
			if a.editing != nil && a.editing.original.ID == ev.ID {
				a.timelineEditor(c, ev)
				return
			}
			body := ui.Text(c, ev.Body).FontSize(12.5).TextColor(ink).MinWidth(0).Selectable()
			if linked {
				body.OnClick(func() { a.locateComment(target) })
			}
		}
	})
}

func (a *App) timelineEditor(c *ui.Context, ev collab.Event) {
	d := a.editing
	stale := !ev.OpenComment() || d.original.Version != ev.Version
	input := ui.TextAreaBase(c.Key("edit-body"), &d.body).Label("编辑评论").
		FillWidth().MinWidth(0).Lines(3, 9).Padding(8).FontSize(12.5).LineHeight(1.55).
		Radius(7).Background(ui.Hex("#FFFFFF")).Border(1, theme.Hairline).ReadOnly(stale)
	d.composing = input.Composing()
	if d.focus {
		end := utf8.RuneCountInString(d.body)
		input.Focus().SetTextSelection(end, end).ScrollIntoView()
		d.focus = false
	}
	if stale {
		ui.Text(c, "评论已更新或已读，请复制草稿后取消。").FontSize(11).TextColor(collabMuted)
	}
	save := func() {
		if a.editing != d || stale || d.composing || strings.TrimSpace(d.body) == "" {
			return
		}
		_, err := a.cloud.timelines.SaveComment(a.current, collab.Event{ID: d.original.ID, Version: d.original.Version, Quote: d.original.Quote, Body: d.body})
		if err != nil {
			a.report(err)
			a.refreshEvents()
			return
		}
		a.editing = nil
		a.refreshEvents()
		a.requestCloudSync()
	}
	input.OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEnter {
			return false
		}
		if d.composing {
			return true
		}
		if k.Mods != ui.Cmd && k.Mods != ui.Ctrl {
			return false
		}
		d.body = k.Text()
		save()
		return true
	})
	ui.Row(c).FillWidth().Justify(ui.End).Gap(6).Children(func() {
		quietButton(c.Key("cancel"), "取消").KeepFocus().Padding(4, 8).OnClick(func() { a.editing = nil }).Children(func() { ui.Text(c, "取消").FontSize(12).TextColor(collabMuted) })
		quietButton(c.Key("save"), "保存").KeepFocus().Padding(4, 10).Disabled(stale || d.composing || strings.TrimSpace(d.body) == "").OnClick(save).Children(func() { ui.Text(c, "保存").FontSize(12).TextColor(collabInk) })
	})
}
