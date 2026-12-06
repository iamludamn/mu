package ui

import (
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/netimage"
	"github.com/iamludamn/mu/internal/theme"
)

const imageDecodeMaxSide = 2400

type picturePreview struct {
	source     ui.ImageSource
	label      string
	start, end int
	buffer     *editor.Buffer
	version    uint64
}

func (t *typesetter) picture(v parser.Inline, children []parser.Inline) {
	line := t.text.LineOf(v.Start)
	if strings.TrimSpace(t.text.Line(line)) != t.text.Slice(v.Start, v.End) {
		return
	}
	start, end := t.text.LineStart(line), t.text.LineEnd(line)
	if t.key.focused && t.key.caret.End() >= start && t.key.caret.Start() <= end {
		return
	}
	u, err := url.Parse(v.Dest)
	if err != nil {
		return
	}
	remote := (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
	p := t.page
	if p.assets == nil {
		p.assets = make(map[string]ui.ImageSource)
	}
	pic, known := p.assets[v.Dest]
	if !remote {
		if u.IsAbs() || u.Host != "" || path.IsAbs(u.Path) || p.imageFile == nil {
			return
		}
		if !known {
			data, err := p.imageFile(u.Path)
			if err == nil {
				if bmp, decodeErr := ui.DecodeBitmapScaled(data, imageDecodeMaxSide); decodeErr == nil {
					pic = bmp
				} else if svg, svgErr := ui.ParseSVG(data); svgErr == nil {
					pic = svg
				}
			}
			p.assets[v.Dest] = pic
		}
		if pic == nil {
			return
		}
	}
	label := inlineText(children)
	if label == "" {
		label = path.Base(u.Path)
	}
	w, h := ui.ImageSize(pic)
	if w <= 0 || h <= 0 {
		w, h = 300, 120
	}
	maxW, maxH := min(readingColumnWidth(t.key.width), float32(700)), float32(320)
	scale := min(float32(1), maxW/w, maxH/h)
	w, h = max(1, w*scale), max(1, h*scale)
	t.lines = append(t.lines, editor.LineStyle{Line: line, LineHeight: max(theme.BodySize*theme.Leading, h+16) / theme.BodySize})
	rowWidth := readingColumnWidth(t.key.width)
	t.marks = append(t.marks, editor.Replacement{Start: start, End: end, Width: rowWidth, Label: label, Interactive: true, Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
		src := pic
		if remote && src == nil {
			next, _ := netimage.Load(c, v.Dest, netimage.Options{MaxSide: imageDecodeMaxSide, NoFade: true})
			if next != nil {
				src = next
				p.assets[v.Dest] = next
				p.ready = false
				c.Invalidate()
			}
		}
		e.PassThrough().Center().Children(func() {
			if src != nil {
				e.Label("")
				ui.ButtonBase(c).Size(w, h).KeepFocus().Cursor(ui.CursorZoomIn).Role(ui.RoleButton).Label(label).
					OnClick(func() {
						if p.onPicture != nil {
							p.onPicture(picturePreview{src, label, start, end, t.key.buffer, t.key.version})
						}
					}).Children(func() {
					ui.Image(c, src).Size(w, h).Fit(ui.Contain)
				})
			} else {
				ui.Text(c, label).TextColor(c.Theme().TextMuted).SingleLine()
			}
		})
	}})
}

func (a *App) openPicture(pic picturePreview) {
	a.dialog = dialog{open: true, kind: imagePreview, picture: pic}
}

func (a *App) closePicture() {
	if a.dialog.kind == imagePreview {
		a.dialog = dialog{}
	}
}

func (a *App) editPicture(pic picturePreview) {
	a.closePicture()
	p := a.page
	if p != nil && p.state.Buffer == pic.buffer && p.state.Buffer.Version() == pic.version {
		p.state.Select(pic.end, pic.end)
		p.scrollTo(pic.buffer.Pos(pic.start).Line)
		a.focusEditor = true
	}
}

func (a *App) pictureModal(c *ui.Context) {
	d := &a.dialog
	pic := d.picture
	ui.DialogBase(c.Key(int(imagePreview)), &d.open, func(back, panel ui.Element) {
		if panel.Dismissed() {
			a.closePicture()
			c.Invalidate()
			return
		}
		top, right, bottom, left := c.SafeArea()
		back.Padding(top, right, bottom, left).Background(ui.RGB(18, 18, 22).Alpha(0.76))
		viewW, viewH := a.layout.width, a.layout.height
		maxW := max(1, min(viewW-64, viewW*0.90))
		maxH := max(1, min(viewH-112, viewH*0.84))
		w, h := ui.ImageSize(pic.source)
		if w <= 0 || h <= 0 {
			w, h = maxW, maxH
		}
		scale := min(2, maxW/w, maxH/h)
		w, h = max(1, w*scale), max(1, h*scale)

		white := ui.RGB(255, 255, 255)
		glass := white.Alpha(0.12)
		buttonSize := a.layout.target(32)
		// Keep the modal active until Space is released so its text input
		// cannot reach the editor when focus returns.
		dismissOnSpace := func(ev ui.InputEvent) bool {
			if ev.Key != ui.KeySpace || ev.Mods != 0 {
				return false
			}
			if ev.Kind == ui.InputKeyUp {
				a.closePicture()
			}
			return ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputKeyUp
		}
		panel.Label("Image preview").Size(viewW, viewH).PassThrough().Center()
		ui.Box(c).Size(w, h).Radius(8).Background(white).
			Shadow(0, 12, 36, 0, ui.RGB(0, 0, 0).Alpha(0.32)).Clip().Children(func() {
			ui.Image(c, pic.source).Size(w, h).Fit(ui.Contain).Role(ui.RoleImage).Label(pic.label)
		})
		ui.ButtonBase(c).Absolute().Top(12).Right(12).Size(buttonSize, buttonSize).
			Radius(buttonSize / 2).Background(glass).Cursor(ui.CursorPointer).
			Role(ui.RoleButton).Label("Close image preview").HandleInput(dismissOnSpace).OnClick(a.closePicture).
			Children(func() { icon(c, closeIcon, 16, white) })
		barW := min(max(w, 260), maxW)
		barY := min((viewH+h)/2+10, viewH-buttonSize-12)
		ui.Row(c).Absolute().Top(barY).Left((viewW-barW)/2).Width(barW).
			AlignItems(ui.Center).Gap(8).Padding(4, 4, 4, 10).Radius(10).Background(glass).
			Children(func() {
				ui.Text(c, pic.label).Grow(1).MinWidth(0).SingleLine().FontSize(13).TextColor(white.Alpha(0.86))
				ui.ButtonBase(c).Height(buttonSize).Padding(0, 10).Radius(7).Background(glass).
					Cursor(ui.CursorPointer).Role(ui.RoleButton).Label("Edit Markdown").HandleInput(dismissOnSpace).
					OnClick(func() { a.editPicture(pic) }).Children(func() {
					ui.Text(c, "Edit Markdown").SingleLine().FontSize(12).TextColor(white)
				})
			})
	})
}
