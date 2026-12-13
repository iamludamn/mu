package ui

import (
	"errors"
	"io/fs"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

type viewport struct {
	width, height float32
	touch         bool
	minTouch      float32
}

func (v viewport) target(desktop float32) float32 {
	if v.touch {
		return max(v.minTouch, desktop)
	}
	return desktop
}

func (v viewport) noteGutter() float32 {
	gutter := float32(30)
	if v.width < 600 {
		gutter = 18
	}
	if v.touch {
		gutter = max(gutter, v.minTouch)
	}
	return gutter
}

func (v viewport) noteMeasure() float32 {
	if v.touch {
		return theme.Measure
	}
	// Keep compact windows close to the edges. Beyond that, each margin
	// takes a fifth of the added width and the text gets the other three.
	margin := max(18, (v.width-360)/5)
	const maxDesktopMeasure = 720
	return min(maxDesktopMeasure, max(1, v.width-2*margin))
}

func (a *App) View(c *ui.Context) {
	zoom := zoomFactors[actualSizeIndex+a.zoomStep]
	c.SetZoom(zoom)
	a.layout.minTouch = max(44, 44/zoom)
	scheme := theme.Classic
	c.SetTheme(scheme.UI)
	w, h := c.Size()
	top, right, bottom, left := c.SafeArea()
	a.layout.width, a.layout.height = w-left-right, h-top-bottom
	a.edited()
	a.refreshEvents()
	if p := a.page; !a.home && !a.dialog.open && p != nil && store.IsUntitled(a.current) && p.inputMethod.marked == nil {
		pastTitle := p.state.Buffer.Pos(p.state.Selection().Head).Line > 0
		if pastTitle && !p.pastTitle {
			a.report(a.nameUntitled())
		}
		p.pastTitle = pastTitle
	}
	state := a.state()
	if !a.dialog.open {
		a.shortcuts(c)
	}
	ui.Column(c).Fill().Background(theme.Shell).Role(ui.RoleMain).Clip().Children(func() {
		if a.home {
			a.messages(c, state)
			a.homepage(c)
			return
		}
		a.noteLayers(c, scheme, state, left, right)
	})
	a.modal(c)
}

const (
	sheetInset  float32 = 4
	sheetBorder float32 = 1
)

func (v viewport) slideOver() bool {
	return v.touch || v.width < 760
}

func (a *App) noteLayers(c *ui.Context, scheme theme.Scheme, state store.SaveState, safeLeft, safeRight float32) {
	target := float32(0)
	if a.sidebarOpen {
		target = 1
	}
	ui.Column(c.Key("note-layers")).Fill().MinHeight(0).Children(func() {
		sheet := ui.Column(c.Key("note-sheet")).Label("Note sheet")
		progress := sheet.AnimateTo("outline", target, sheetSlide)
		slideOver := a.layout.slideOver()
		streamWidth := float32(collabWidth)
		if slideOver {
			streamWidth = max(1, min(collabWidth, a.layout.width-44))
		}
		streamTarget := float32(0)
		if a.collabOpen && a.diffEventID == "" {
			streamTarget = 1
		}
		var streamProgress float32
		if a.edgeDrag.active && !slideOver {
			streamProgress = sheet.Jump("timeline", a.edgeDrag.progress)
		} else {
			streamProgress = sheet.AnimateTo("timeline", streamTarget, sheetSlide)
		}
		sidebarWidth := float32(232)
		if slideOver {
			sidebarWidth = max(sheetInset, min(264, a.layout.width-56))
		}
		sheetLeft := sheetInset + progress*(sidebarWidth-sheetInset)
		sheetWidth := a.layout.width - 2*sheetInset
		if !slideOver {
			sheetWidth = a.layout.width - sheetInset - sheetLeft - streamProgress*streamWidth
		}
		content := a.layout
		content.width = max(1, sheetWidth-2*sheetBorder)
		bar := c.TitleBar()
		topInset := sheetInset
		if hasMacWindowControls(bar) {
			topInset /= c.Zoom()
		}
		safeTop, _, _, _ := c.SafeArea()
		sheet.Absolute().Left(sheetLeft).Top(topInset).Bottom(sheetInset).Width(max(1, sheetWidth)).
			ZIndex(2).Background(scheme.UI.Background).Radius(8).Border(sheetBorder, theme.Hairline).
			Shadow(0, 2, 10, 0, ui.RGB(0, 0, 0).Alpha(0.05)).Clip().Children(func() {
			a.noteNav(c, content.width, safeLeft+sheetLeft, safeTop+topInset, safeRight)
			a.messages(c, state)
			if a.diffEventID != "" {
				a.diffWorkspace(c, content)
			} else {
				a.workspace(c, scheme, content)
			}
			if slideOver && a.sidebarOpen {
				ui.ButtonBase(c.Key("dismiss-outline")).Label("Close outline").KeepFocus().
					Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(3).
					Background(ui.Transparent).OnClick(a.toggleSidebar)
			}
			if slideOver && a.collabOpen && a.diffEventID == "" {
				ui.ButtonBase(c.Key("dismiss-timeline")).Label("关闭事件流").KeepFocus().
					Absolute().Left(0).Top(a.streamOverlayTop(c)).Bottom(0).Right(streamWidth - sheetInset).ZIndex(3).
					Background(ui.Transparent).OnClick(a.toggleCollab)
			}
			if a.diffEventID == "" {
				a.outlineToggle(c, content)
			}
		})
		if !a.layout.touch {
			// The shell shows around the sheet and between it and the sidebar.
			// Give its exposed title-bar area the same window gestures.
			ui.Box(c.Key("note-title-edge")).Absolute().Left(0).Right(0).Top(0).
				Height(max(topInset, bar.Height-safeTop)).DragWindow()
		}
		if streamProgress > .001 {
			a.eventStream(c, streamWidth, streamProgress, slideOver)
		}
		if !slideOver && a.diffEventID == "" {
			a.collabEdge(c, sheetLeft+sheetWidth, max(35, bar.Height-safeTop), streamWidth, streamProgress)
		}
		if progress > 0.001 {
			a.documentOutline(c, sidebarWidth, progress)
		}
	})
}

func (a *App) shortcuts(c *ui.Context) {
	a.zoomShortcuts(c)
	bind := func(key ui.Key, action func()) {
		c.OnWindowShortcut(commandKey(), key, func() {
			if !c.ShortcutRepeated() {
				action()
			}
		})
	}
	bind(ui.KeyK, a.openPalette)
	bind(ui.KeyN, a.newNote)
	bind(ui.KeyS, func() { a.report(a.Flush()) })
	bind(ui.KeyBracketLeft, a.showHome)
	if !a.home {
		bind(ui.KeyBackslash, a.toggleCollab)
		c.OnWindowShortcut(commandKey()|ui.Shift, ui.KeyM, a.beginComment)
		if a.editing != nil {
			if !a.editing.composing {
				c.OnWindowShortcut(0, ui.KeyEscape, func() { a.editing = nil })
			}
		} else if a.diffEventID != "" {
			c.OnWindowShortcut(0, ui.KeyUp, func() { a.jumpDiff(-1) })
			c.OnWindowShortcut(0, ui.KeyDown, func() { a.jumpDiff(1) })
			c.OnWindowShortcut(0, ui.KeyEscape, a.closeDiff)
		} else if a.collabOpen && !a.comment.open {
			c.OnWindowShortcut(0, ui.KeyEscape, a.toggleCollab)
		}
		c.OnWindowShortcut(commandKey()|ui.Shift, ui.KeyO, func() {
			if !c.ShortcutRepeated() {
				a.toggleSidebar()
			}
		})
		if a.sidebarOpen {
			c.OnWindowShortcut(0, ui.KeyEscape, func() { a.sidebarOpen = false })
		}
	}
}

func (a *App) messages(c *ui.Context, state store.SaveState) {
	if state.Err == nil && a.notice == "" {
		return
	}
	t := c.Theme()
	panel := ui.Row(c).Padding(6, 14).Gap(8).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	if state.Err != nil {
		panel.Column().AlignItems(ui.Stretch)
	}
	panel.Children(func() {
		if state.Err != nil {
			message := state.Err.Error()
			if errors.Is(state.Err, fs.ErrNotExist) {
				message = "This note was removed from disk"
			}
			ui.Text(c, "Could not save · "+message).Role(ui.RoleAlert).FontSize(12).MinWidth(0)
			ui.Row(c).Gap(8).Children(func() {
				ui.Button(c, "Save as").Height(a.layout.target(28)).OnClick(func() { a.form(saveCopy, a.current) })
				ui.Button(c, "Discard changes").Height(a.layout.target(28)).OnClick(func() { a.form(discardDraft, a.current) })
				ui.Button(c, "Retry").Height(a.layout.target(28)).OnClick(func() { a.report(a.Flush()) })
			})
		} else {
			ui.Text(c, a.notice).Role(ui.RoleAlert).FontSize(12).TextColor(t.Text).Grow(1).MinWidth(0)
			a.tool(c, closeIcon, "Dismiss").OnClick(func() { a.notice = "" })
		}
	})
}
