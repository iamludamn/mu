package ui

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

type command struct {
	title, hint string
	image       *ui.SVG
	score       int
	run         func()
}

func (a *App) openPalette() {
	a.picker = false
	a.dialog = dialog{open: true, kind: palette, focus: true}
	a.filterCommands()
}

const maxRecentPaletteNotes = 3

func (a *App) filterCommands() {
	d := &a.dialog
	d.results = nil
	query := strings.ToLower(strings.TrimSpace(d.input))
	add := func(title, hint, match string, image *ui.SVG, run func()) {
		if score, ok := fuzzy(strings.ToLower(match), query); ok {
			d.results = append(d.results, command{title, hint, image, score, run})
		}
	}
	notesAdded := 0
	for _, e := range a.catalog.Search("", store.ByModified) {
		if e.Dir {
			continue
		}
		if query == "" {
			if !a.home && e.Path == a.current {
				continue
			}
			if notesAdded >= maxRecentPaletteNotes {
				break
			}
		}
		dir := path.Dir(e.Path)
		if dir == "." {
			dir = ""
		}
		if detail := a.titleDetail(e); detail != "" {
			dir = detail
		}
		before := len(d.results)
		add(e.Title(), dir, e.Title()+" "+e.Path, fileIcon, func() {
			a.report(a.open(e.Path))
		})
		if len(d.results) > before {
			notesAdded++
		}
	}
	add("New note", shortcut("N"), "New note", composeIcon, a.newNote)
	if !a.home {
		add("Insert table", "", "Insert table 表格 插入表格", composeIcon, a.insertTable)
		add("Back to library", shortcut("\\"), "Back to library", homeIcon, a.showHome)
	}
	label, image := "Switch to dark mode", moonIcon
	if a.dark {
		label, image = "Switch to light mode", sunIcon
	}
	add(label, "", label, image, a.toggleTheme)
	if a.cloud.stateFile != "" {
		add("Cloud sync", "", "Cloud sync settings", cloudIcon, func() { a.form(cloudSettings, "") })
	}
	for _, p := range theme.Palettes {
		if p != a.palette {
			label := "Use " + p.Name + " palette"
			add(label, "", label, sunIcon, func() { a.setAppearance(p, a.dark) })
		}
	}
	for _, name := range keySoundNames {
		if name != a.keySound {
			label := "Keyboard sound: " + name
			add(label, "", label+" 键盘声 音效", settingsIcon, func() { a.setKeySound(name) })
		}
	}
	slices.SortStableFunc(d.results, func(a, b command) int { return cmp.Compare(b.score, a.score) })
	d.selection = 0
	d.list.ScrollIntoView(0)
}

// Prefer contiguous matches, then subsequences with short gaps.
func fuzzy(text, query string) (int, bool) {
	if query == "" {
		return 0, true
	}
	if i := strings.Index(text, query); i >= 0 {
		return 10000 - i, true
	}
	want := []rune(query)
	at, score, prev := 0, 0, -1
	for i, r := range []rune(text) {
		if r != want[at] {
			continue
		}
		score -= i - prev - 1
		prev = i
		at++
		if at == len(want) {
			return score, true
		}
	}
	return 0, false
}

func (a *App) runCommand(i int) {
	d := &a.dialog
	if i < 0 || i >= len(d.results) {
		return
	}
	run := d.results[i].run
	d.open = false
	run()
}

func (a *App) paletteView(c *ui.Context) {
	t, d := c.Theme(), &a.dialog
	ui.Row(c).Height(52).Padding(0, 16).Gap(10).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		icon(c, searchIcon, 18, t.TextMuted)
		in := ui.TextInputBase(c.Key("command-query"), &d.input).Grow(1).Height(a.layout.target(36)).
			FocusRing(false).CaretColor(t.Focus).FontSize(15).Label("Find a command or note").Placeholder("Find a command or note…").
			Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnGo)
		if d.focus {
			in.Focus()
			d.focus = false
		}
		in.OnChange(a.filterCommands).OnSubmit(func() { a.runCommand(d.selection) }).OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 || len(d.results) == 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				d.selection = (d.selection + 1) % len(d.results)
			case ui.KeyUp:
				d.selection = (d.selection + len(d.results) - 1) % len(d.results)
			default:
				return false
			}
			d.list.ScrollIntoView(d.selection)
			return true
		})
		if a.layout.touch {
			a.tool(c, closeIcon, "Close command palette").KeepFocus().OnClick(func() { d.open = false })
		} else {
			mono(c, "Esc").Border(1, t.Border).Radius(4).Padding(1, 5)
		}
	})
	if len(d.results) == 0 {
		ui.Text(c, "No matching commands or notes").Padding(20).TextColor(t.TextMuted)
	} else {
		rowHeight := a.layout.target(35)
		h := min(float32(min(len(d.results), 7))*rowHeight+12, max(rowHeight+12, a.layout.height-108))
		ui.List(c, &d.list, len(d.results), func(i int) {
			item := d.results[i]
			b := quietButton(c, item.title).KeepFocus().Height(rowHeight).Justify(ui.Start).Gap(9).Padding(0, 10)
			color := t.TextMuted
			if i == d.selection {
				b.Background(t.SurfaceHover).AccessSelected(true)
				color = t.Focus
			}
			b.Children(func() {
				icon(c, item.image, 15, color)
				ui.Text(c, item.title).Grow(1).MinWidth(0).SingleLine()
				if item.hint != "" {
					mono(c, item.hint).MaxWidth(140)
				}
			}).OnClick(func() { a.runCommand(i) })
		}).Scrollbars(false).Height(h).Padding(6).Label("Search results")
	}
	if a.layout.touch {
		return
	}
	ui.Row(c).Padding(7, 15).Gap(16).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		mono(c, "↑ ↓  Select")
		mono(c, "↵  Open")
	})
}
