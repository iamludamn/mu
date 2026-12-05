package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

const writingScrollMargin = 3

type page struct {
	pathCopiedUntil      time.Time
	cell                 *cellInput
	slash                slashMenu
	cue                  styleCue
	refocusBody          bool
	state                editor.State
	input                ui.Handle
	markdown             *parser.Document
	inputMethod          *textInput
	outlineOpen          bool
	outlineWasHovered    bool
	suppressOutlineHover bool
	headings             []documentHeading
	ready                bool
	last                 pageLayout
	decoration           documentPaint
	assets               map[string]ui.ImageSource
	imageFile            func(string) ([]byte, error)
	onKeySound           func(keySoundKind)
}

type pageLayout struct {
	version    uint64
	buffer     *editor.Buffer
	caret      editor.Selection
	width      float32
	taskTarget float32
	focused    bool
	theme      *editor.Theme
}

func newPage(body string) *page {
	buffer := editor.NewBuffer(body)
	buffer.SetLanguage(editor.LanguageNamed("Markdown"))
	p := &page{markdown: parser.New(parser.GFM | parser.ExtFootnotes), state: editor.State{
		Buffer: buffer, Label: "Note body", Placeholder: "Write your first line…", SoftWrap: true,
		LineNumbers: editor.LineNumbersOff, Whitespace: editor.WhitespaceNone, LineHeight: theme.Leading,
		NoActiveLine: true, NoAutoClose: true, NoFolding: true, NoIndentGuides: true,
		NoScrollbars: true, NoScrollPastEnd: true, ScrollMargin: writingScrollMargin, NoDefinitionClick: true, NoPointerHover: true,
	}}
	p.inputMethod = &textInput{state: &p.state, stored: buffer, writeKey: p.writeKey, inCode: p.inCode}
	p.markdown.Set(buffer.String())
	p.indexHeadings()
	if p.markdown.Len() > 1 {
		if b := p.markdown.Block(1); b.Kind == parser.Heading && p.markdown.LineCount(1) > 0 {
			_, start := p.markdown.Line(1, 0)
			p.state.Select(start, start)
		}
	}
	return p
}

func (a *App) workspace(c *ui.Context, scheme theme.Scheme, measure float32) {
	width := a.layout.width
	gutter := float32(30)
	if width < 600 {
		gutter = 18
	}
	p := a.page
	st := &p.state
	services := c.Services()
	st.Font = ui.Font{Family: theme.ProseFont, Size: theme.BodySize, Weight: 400}
	st.Theme = scheme.Editor
	st.NoScrollPastEnd = !a.layout.touch || !st.Focused()
	p.onKeySound = a.playKeySound
	p.inputMethod.onKeySound = a.playKeySound
	p.inputMethod.onSlash = p.triggerSlash
	st.OnInput = func(ev ui.InputEvent) bool {
		a.playInputSound(ev)
		if ev.Kind == ui.InputPointerDown {
			p.closeSlash()
			if p.cell != nil {
				p.cell = nil
				p.ready = false
			}
		}
		if a.slashKey(ev) {
			return true
		}
		if ev.Kind == ui.InputText && ev.Text == "/" {
			st.Insert("/")
			p.triggerSlash()
			return true
		}
		if p.pasteLink(ev, services) {
			return true
		}
		if a.layout.touch && ev.Kind == ui.InputZoom {
			a.pinchZoom(ev.Scale)
			return true
		}
		if p.inputMethod.marked != nil {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
				p.inputMethod.cancel()
				return true
			}
			if ev.Kind == ui.InputCommand || ev.Kind == ui.InputPointerDown {
				p.inputMethod.UnmarkText()
			}
		}
		if ev.Kind == ui.InputKeyDown && p.styleKey(ev.Key, ev.Mods) {
			return true
		}
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift) && p.indentList(ev.Mods == ui.Shift) {
			return true
		}
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEnter && ev.Mods == ui.Shift && (p.continueList() || p.continueQuote()) {
			return true
		}
		if (ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter || ev.Kind == ui.InputCommand && ev.Text == "newline") && p.writeKey("\n") {
			return true
		}
		if ev.Kind == ui.InputText && ev.Text == " " && p.writeKey(" ") {
			return true
		}
		if ev.Kind == ui.InputText && ev.Text != "" && p.inputMethod.insertSpaced(ev.Text) {
			return true
		}
		backspace := ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyBackspace || ev.Kind == ui.InputCommand && ev.Text == "delete"
		if p.editCodePillBoundary(ev, backspace) || backspace && p.backspaceMarker() {
			return true
		}
		if ev.Kind == ui.InputKeyDown && ev.Mods == commandKey() && ev.Key == ui.KeyK {
			if !ev.Repeat {
				a.openPalette()
			}
			return true
		}
		return false
	}
	top, bottom := float32(24), float32(48)
	if width < 600 || a.layout.height < 540 {
		top, bottom = 16, 24
	}
	left := gutter
	if a.layout.touch && len(p.headings) > 0 {
		left = max(left, a.outlineEdge()+a.layout.target(44))
	}
	ui.Column(c.Key(a.current)).Width(width).FillHeight().MinHeight(0).AlignItems(ui.Center).Padding(top, gutter, bottom, left).Children(func() {
		contentWidth := max(1, min(measure, width-left-gutter))
		p.inputMethod.width = contentWidth
		p.inputMethod.layoutDocument = func() bool {
			return p.layoutDocument(contentWidth, a.layout.target(20), scheme, a.follow)
		}
		p.inputMethod.layoutDocument()
		focused := p.last.focused
		ui.Column(c.Key("page backdrop")).Width(contentWidth).Grow(1).MinHeight(0).Clip().Children(func() {
			p.inputMethod.restoreViewport()
			e := editor.View(c.Key("writing"), st).Fill().MinHeight(0).Bind(&p.input)
			e.HandleTextInput(p.inputMethod).DrawOver(p.drawDocument)
			// The editor resolves soft wraps during its own paint, including on
			// IME buffer swaps. Paint the backgrounds below text and widgets.
			if len(p.decoration.quotes) != 0 || len(p.decoration.codeBackgrounds) != 0 {
				e.Children(func() {
					ui.Box(c.Key("document backgrounds")).Absolute().Left(0).Right(0).Top(0).Bottom(0).
						ZIndex(-1).IgnoreInput(true).Draw(p.drawDocumentBackgrounds)
				})
			}
			if st.Focused() != focused {
				c.Invalidate()
			}
			if (a.focusEditor || p.refocusBody) && !a.dialog.open {
				p.refocusBody = false
				e.Focus()
				a.focusEditor = false
			}
			p.syncSlash()
			a.slashOverlay(c, contentWidth)
			p.styleCueOverlay(c)
		})
		if a.layout.touch && !a.dialog.open && !a.picker {
			a.backEdge(c, gutter)
		}
	})
	a.edited()
}

// layoutDocument serves both the rendered editor and synchronous text input
// queries between frames. Replacement widgets are built later by editor.View.
func (p *page) layoutDocument(width, taskTarget float32, scheme theme.Scheme, follow func(string, ui.Services)) bool {
	st := &p.state
	k := pageLayout{
		version: st.Buffer.Version(), buffer: st.Buffer, caret: st.Selection(), width: width,
		taskTarget: taskTarget, focused: st.Focused(), theme: scheme.Editor,
	}
	if p.ready && k == p.last {
		return false
	}
	if !p.ready || k.version != p.last.version || k.buffer != p.last.buffer {
		p.markdown.Set(p.inputMethod.text())
		p.indexHeadings()
	}
	p.typeset(k, scheme, follow)
	p.ready, p.last = true, k
	return true
}

func (a *App) follow(dest string, services ui.Services) {
	if a.page != nil {
		a.page.inputMethod.UnmarkText()
	}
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
				a.report(fmt.Errorf("Linked note not found: %s", u.Path))
			} else {
				a.report(err)
			}
			return
		}
	}
	if u.Fragment != "" {
		p := a.page
		p.markdown.Set(p.state.Buffer.String())
		for i := 1; i < p.markdown.Len(); i++ {
			b := p.markdown.Block(i)
			if b.Kind == parser.Heading && markdown.Slug(inlineText(p.markdown.Inlines(i))) == u.Fragment {
				at := b.Start
				if p.markdown.LineCount(i) > 0 {
					_, at = p.markdown.Line(i, 0)
				}
				p.state.Select(at, at)
				p.scrollTo(p.state.Buffer.Pos(b.Start).Line)
				return
			}
		}
	}
}

func (p *page) scrollTo(line int) {
	// An explicit navigation takes precedence over a just-committed IME view.
	p.inputMethod.viewport = nil
	p.state.ScrollTo(line)
}

// The editor treats a replacement as one character. Enter inline code at
// its source boundary, or delete just the adjacent backtick.
func (p *page) editCodePillBoundary(ev ui.InputEvent, backspace bool) bool {
	key := ui.KeyUnknown
	if ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
		key = ev.Key
	}
	if !backspace && key != ui.KeyLeft && key != ui.KeyRight && key != ui.KeyDelete {
		return false
	}
	st := &p.state
	s := st.Selection()
	if !s.Empty() || p.last.version != st.Buffer.Version() || p.last.buffer != st.Buffer {
		return false
	}
	for _, pill := range p.decoration.codePills {
		switch {
		case s.Head == pill.end && backspace:
			st.Select(pill.end-1, pill.end)
			return st.Run(editor.Backspace)
		case s.Head == pill.end && key == ui.KeyLeft:
			st.Select(pill.end-1, pill.end-1)
			return true
		case s.Head == pill.start && key == ui.KeyRight:
			st.Select(pill.start+1, pill.start+1)
			return true
		case s.Head == pill.start && key == ui.KeyDelete:
			st.Select(pill.start, pill.start+1)
			return st.Run(editor.Delete)
		}
	}
	return false
}

func (p *page) backspaceMarker() bool {
	st := &p.state
	s := st.Selection()
	if !s.Empty() {
		return false
	}
	for _, r := range st.Replacements() {
		if r.End == s.Head && r.Text == "" && r.Content == nil && st.Buffer.Pos(r.Start).Line == st.Buffer.Pos(r.End).Line {
			st.Buffer.Edit(editor.Edit{Start: r.Start, End: r.End})
			st.Select(r.Start, r.Start)
			return true
		}
	}
	return false
}
