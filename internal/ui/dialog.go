package ui

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

type dialogKind uint8

const (
	palette dialogKind = iota
	newNote
	newFolder
	renameItem
	deleteItem
	saveCopy
	discardDraft
)

func (kind dialogKind) confirmation() bool { return kind == deleteItem || kind == discardDraft }

type dialog struct {
	open      bool
	kind      dialogKind
	target    string
	input     string
	message   string
	focus     bool
	selection int
	results   []command
	list      ui.ListState
}

func (a *App) form(kind dialogKind, target string) {
	d := dialog{kind: kind, target: target, open: true, focus: true}
	switch kind {
	case newNote, newFolder:
		if target != "." {
			d.input = target + "/"
		}
	case renameItem:
		d.input = target
	case saveCopy:
		d.input = strings.TrimSuffix(target, path.Ext(target)) + "（副本）.md"
	}
	a.picker = false
	a.dialog = d
}

func (a *App) modal(c *ui.Context) {
	d := &a.dialog
	if !d.open {
		return
	}
	ui.DialogBase(c.Key(int(d.kind)), &d.open, func(back, panel ui.Element) {
		t := c.Theme()
		top, right, bottom, left := c.SafeArea()
		back.Padding(top, right, bottom, left).Background(ui.RGBA(9, 9, 11, 0.22))
		panel.Width(410).MaxWidthPercent(94).Radius(theme.Radius).Background(t.Background).Border(1, t.Border).Clip()
		if d.kind == palette {
			panel.Width(480).Label("命令面板")
			a.paletteView(c)
			return
		}
		title, submit := "新建笔记", "创建"
		switch d.kind {
		case newFolder:
			title = "新建文件夹"
		case renameItem:
			title, submit = "重命名", "保存"
		case deleteItem:
			title, submit = "删除确认", "删除"
		case saveCopy:
			title, submit = "另存为副本", "另存为"
		case discardDraft:
			title, submit = "放弃本次更改？", "放弃更改"
		}
		panel.Label(title).Padding(20).Gap(14)
		ui.Text(c, title).FontSize(18).FontWeight(650)
		if d.kind.confirmation() {
			message := "永久删除这篇笔记？"
			if d.kind == discardDraft {
				message = "重新载入磁盘版本。如果文件已移除，将关闭这篇笔记。"
			} else if a.catalog[d.target].Dir {
				message = "永久删除这个文件夹及其中的全部文件？"
			}
			ui.Text(c, message)
			mono(c, d.target).Tooltip(d.target)
		} else {
			ui.Column(c).Gap(6).Children(func() {
				mono(c, a.rootName+" /")
				hint := "笔记名称.md"
				if d.kind == newFolder {
					hint = "文件夹名称"
				}
				in := ui.TextInput(c, &d.input).Placeholder(hint).Label("相对路径").Height(a.layout.target(36)).
					Font(theme.Mono).CaretColor(theme.Blue).Background(t.Background).
					Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnDone)
				if d.focus {
					in.Focus()
					if d.kind == renameItem || d.kind == saveCopy {
						base := path.Base(d.input)
						start := utf8.RuneCountInString(d.input) - utf8.RuneCountInString(base)
						if !a.catalog[d.target].Dir {
							base = strings.TrimSuffix(base, path.Ext(base))
						}
						in.SetTextSelection(start, start+utf8.RuneCountInString(base))
					}
					d.focus = false
				}
				in.OnChange(func() { d.message = "" }).OnSubmit(a.submit)
			})
		}
		if d.message != "" {
			ui.Text(c, d.message).FontSize(12).TextColor(t.TextMuted).Role(ui.RoleAlert)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			cancel := ui.Button(c, "取消").KeepFocus().Height(a.layout.target(30)).OnClick(func() { d.open = false })
			if d.kind.confirmation() {
				cancel.AutoFocus()
			}
			ui.PrimaryButton(c, submit).KeepFocus().Height(a.layout.target(30)).Disabled(!d.kind.confirmation() && strings.TrimSpace(d.input) == "").OnClick(a.submit)
		})
	})
}

func (a *App) submit() {
	d := &a.dialog
	if err := a.applyForm(); err != nil {
		switch {
		case errors.Is(err, fs.ErrExist):
			d.message = "同名文件或文件夹已存在。"
		case errors.Is(err, fs.ErrNotExist):
			d.message = "找不到文件或上级文件夹。"
		default:
			d.message = err.Error()
		}
		return
	}
	d.open = false
}

func (a *App) applyForm() error {
	d := &a.dialog
	if d.kind == discardDraft {
		return a.reloadDraft()
	}
	name := strings.TrimSpace(d.input)
	if d.kind != deleteItem {
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") {
			return errors.New("请输入工作区内的相对路径，使用 / 分隔文件夹")
		}
		note := d.kind != newFolder && !(d.kind == renameItem && a.catalog[d.target].Dir)
		if note && !strings.EqualFold(path.Ext(name), ".md") {
			name += ".md"
		}
	}
	changesCurrent := within(a.current, d.target)
	if d.kind == newNote || (d.kind == renameItem && changesCurrent) {
		if err := a.finishEditing(); err != nil {
			return err
		}
	}
	switch d.kind {
	case newNote:
		if err := a.files.Create(name, ""); err != nil {
			return err
		}
		a.bind(name, "")
		a.home, a.focusEditor = false, true
	case saveCopy:
		a.edited()
		if err := a.draft.SaveAs(name); err != nil {
			return err
		}
		a.current = name
		a.home, a.focusEditor = false, true
	case newFolder:
		if err := a.files.Mkdir(name); err != nil {
			return err
		}
		a.folder = name
	case renameItem:
		if err := a.files.Rename(d.target, name); err != nil {
			return err
		}
		if within(a.folder, d.target) {
			a.folder = name + strings.TrimPrefix(a.folder, d.target)
		}
		if within(a.current, d.target) {
			a.bind(name+strings.TrimPrefix(a.current, d.target), a.text)
		}
	case deleteItem:
		if changesCurrent {
			if err := a.draft.Delete(d.target); err != nil {
				return err
			}
			a.bind("", "")
		} else if err := a.files.Delete(d.target); err != nil {
			return err
		}
	}
	a.notice = ""
	if d.kind == newFolder {
		a.query = ""
	}
	if err := a.scan(); err != nil {
		return err
	}
	if d.kind == deleteItem && a.current == "" {
		a.fallback()
	}
	return nil
}

func within(name, dir string) bool {
	return name == dir || strings.HasPrefix(name, dir+"/")
}
