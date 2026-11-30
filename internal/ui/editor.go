package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func (a *App) workspace(c *ui.Context, scheme theme.Scheme) {
	if a.current == "" {
		ui.Column(c).Fill().Center().Gap(14).Children(func() {
			ui.Text(c, "没有打开的笔记").TextColor(c.Theme().TextMuted)
			ui.PrimaryButton(c, "新建笔记").OnClick(func() { a.form(newNote, a.parentDir()) })
		})
		return
	}
	width := a.layout.width
	if a.pinnedSidebar() {
		width -= theme.SidebarWidth
	}
	stacked := a.mode == split && width < 780
	gutter, top := float32(36), float32(38)
	if width < 550 || a.mode == split {
		gutter = 22
		top = 22
	}
	editorBottom, previewBottom := float32(32), float32(58)
	if stacked && a.layout.height < 540 {
		top, editorBottom, previewBottom = 10, 12, 16
	}
	paneWidth := width
	if a.mode == split && !stacked {
		paneWidth = (width - 1) / 2
	}
	a.md.Theme = scheme.Markdown
	if paneWidth-2*gutter < 480 {
		a.md.Theme = scheme.NarrowMarkdown
	}
	panes := ui.Row(c.Key(a.current)).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	if stacked {
		panes.Column()
	}
	panes.Children(func() {
		// Keep the native editor mounted so mode changes preserve its undo history.
		ui.Column(c.Key("source")).Hidden(a.mode == preview).Grow(1).Basis(0).MinWidth(0).MinHeight(0).
			AlignItems(ui.Center).Padding(0, gutter).Children(func() {
			in := ui.TextAreaBufferBase(c, a.buffer).FillWidth().MaxWidth(theme.Measure).Grow(1).MinHeight(0).
				Padding(top, 0, editorBottom, 0).FontSize(theme.BodySize).LineHeight(theme.Leading).CaretColor(theme.Blue).
				FocusRing(false).Label("Markdown 原文").Placeholder("写下第一行…").OnChange(a.edited)
			if a.startEditor {
				in.SetTextSelection(0, 0)
				a.startEditor = false
			}
			if a.focusEditor && a.mode != preview && !a.dialog.open {
				in.Focus()
				a.focusEditor = false
			}
		})
		if stacked {
			ui.Box(c).Height(1).Shrink(0).Background(c.Theme().Border)
		} else if a.mode == split {
			ui.Box(c).Width(1).Shrink(0).Background(c.Theme().Border)
		}
		if a.mode != edit {
			ui.Scroll(c.Key("preview")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Label("Markdown 预览").
				Padding(top, gutter, previewBottom, gutter).AlignItems(ui.Center).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(theme.Measure).Shrink(0).Children(func() {
					if stamp := a.catalog[a.current].Modified; !stamp.IsZero() {
						ui.Row(c).Gap(6).Margin(0, 0, 12, 0).Children(func() {
							icon(c, timeIcon, 12, c.Theme().TextMuted)
							mono(c, "修改于 "+stamp.Local().Format("2006-01-02 15:04"))
						})
					}
					services := c.Services()
					a.md.OnLink = func(dest string) { a.follow(dest, services) }
					markdown.View(c, a.text, &a.md)
				})
			})
		}
	})
}

func (a *App) follow(dest string, services ui.Services) {
	if ui.SafeToOpen(dest) {
		services.OpenURL(dest)
		return
	}
	u, err := url.Parse(dest)
	if err != nil || u.IsAbs() || u.Host != "" || path.IsAbs(u.Path) {
		a.report(store.ErrPath)
		return
	}
	if u.Path != "" {
		if err := a.open(path.Join(path.Dir(a.current), u.Path)); err != nil {
			if errors.Is(err, fs.ErrNotExist) && (a.draft == nil || !a.draft.State().Dirty) {
				a.report(fmt.Errorf("找不到链接的笔记「%s」", u.Path))
			} else {
				a.report(err)
			}
			return
		}
	}
	a.md.Anchor = u.Fragment
	a.md.AnchorVersion++
}

func (a *App) checkTask(line int, checked bool) {
	snapshot := a.buffer.Snapshot()
	if line < 1 || line > snapshot.LineCount() {
		return
	}
	start, end := snapshot.LineRange(line - 1)
	text := snapshot.Slice(start, end)
	for i := 0; i+2 < len(text); i++ {
		if text[i] != '[' || text[i+2] != ']' || !strings.ContainsRune(" xX", rune(text[i+1])) {
			continue
		}
		mark := " "
		if checked {
			mark = "x"
		}
		at := start + utf8.RuneCountInString(text[:i+1])
		a.buffer.Replace(at, at+1, mark)
		a.edited()
		return
	}
}
