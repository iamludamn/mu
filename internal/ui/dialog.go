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
	newFolder
	renameItem
	deleteItem
	saveCopy
	discardDraft
	cloudSettings
	imagePreview
)

func (kind dialogKind) confirmation() bool { return kind == deleteItem || kind == discardDraft }

type dialog struct {
	open      bool
	kind      dialogKind
	page      palettePage
	target    string
	input     string
	token     string
	message   string
	focus     bool
	selection int
	results   []command
	list      ui.ListState
	picture   picturePreview
}

func (a *App) form(kind dialogKind, target string) {
	d := dialog{kind: kind, target: target, open: true, focus: true}
	switch kind {
	case cloudSettings:
		d.input = a.cloud.url
	case newFolder:
		if target != "." {
			d.input = target + "/"
		}
	case renameItem:
		d.input = target
	case saveCopy:
		d.input = strings.TrimSuffix(target, path.Ext(target)) + " (copy).md"
	}
	a.picker = false
	a.dialog = d
}

func (a *App) modal(c *ui.Context) {
	d := &a.dialog
	if !d.open {
		return
	}
	if d.kind == imagePreview {
		a.pictureModal(c)
		return
	}
	ui.DialogBase(c.Key(int(d.kind)), &d.open, func(back, panel ui.Element) {
		a.zoomShortcuts(c)
		t := c.Theme()
		top, right, bottom, left := c.SafeArea()
		back.Padding(top, right, bottom, left).Background(t.Text.Alpha(0.22))
		panel.Width(410).MaxWidthPercent(94).Radius(theme.Radius).Background(t.Background).Border(1, t.Border).Clip()
		if d.kind == cloudSettings {
			a.cloudPanel(c, panel)
			return
		}
		if d.kind == palette {
			panel.Width(480).Label("Command palette")
			a.paletteView(c)
			return
		}
		title, submit := "New folder", "Create"
		switch d.kind {
		case renameItem:
			title, submit = "Rename", "Save"
		case deleteItem:
			title, submit = "Confirm deletion", "Delete"
		case saveCopy:
			title, submit = "Save a copy", "Save as"
		case discardDraft:
			title, submit = "Discard your changes?", "Discard changes"
		}
		panel.Label(title).Padding(20).Gap(14)
		ui.Text(c, title).FontSize(18).FontWeight(650)
		if d.kind.confirmation() {
			message := "Permanently delete this note?"
			if d.kind == discardDraft {
				message = "Reload the version on disk? If the file was removed, this note will close."
			} else if a.catalog[d.target].Dir {
				message = "Permanently delete this folder and everything in it?"
			}
			ui.Text(c, message)
			mono(c, d.target).Tooltip(d.target)
		} else {
			ui.Column(c).Gap(6).Children(func() {
				mono(c, a.rootName+" /")
				hint := "Note name.md"
				if d.kind == newFolder {
					hint = "Folder name"
				}
				in := ui.TextInput(c, &d.input).Placeholder(hint).Label("Relative path").Height(a.layout.target(36)).
					Font(theme.Mono).CaretColor(t.Focus).Background(t.Background).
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
			cancel := ui.Button(c, "Cancel").KeepFocus().Height(a.layout.target(30)).OnClick(func() { d.open = false })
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
			d.message = "A file or folder with that name already exists."
		case errors.Is(err, fs.ErrNotExist):
			d.message = "The file or its parent folder could not be found."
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
			return errors.New("Enter a path relative to the workspace, using / between folders")
		}
		note := d.kind != newFolder && !(d.kind == renameItem && a.catalog[d.target].Dir)
		if note && !strings.EqualFold(path.Ext(name), ".md") {
			name += ".md"
		}
	}
	changesCurrent := within(a.current, d.target)
	if d.kind == renameItem && changesCurrent {
		if err := a.flushEditing(); err != nil {
			return err
		}
	}
	switch d.kind {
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
		if a.cloud.timelines != nil {
			if err := a.cloud.timelines.QueueRename(d.target, name); err != nil {
				return err
			}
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
		if a.cloud.timelines != nil {
			if err := a.cloud.timelines.Delete(d.target); err != nil {
				return err
			}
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
