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
				if bmp, decodeErr := ui.DecodeBitmapScaled(data, 1600); decodeErr == nil {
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
	maxW, maxH := min(t.key.width-28, float32(700)), float32(320)
	scale := min(float32(1), maxW/w, maxH/h)
	w, h = max(1, w*scale), max(1, h*scale)
	t.lines = append(t.lines, editor.LineStyle{Line: line, LineHeight: max(theme.BodySize*theme.Leading, h+8) / theme.BodySize})
	// The editor starts text 8 pt inside the writing column. Reserve the
	// same inset on the right and center the image in the entire row.
	rowWidth := max(1, t.key.width-16)
	t.marks = append(t.marks, editor.Replacement{Start: start, End: end, Width: rowWidth, Label: label, Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
		src := pic
		if remote && src == nil {
			next, _ := netimage.Load(c, v.Dest, netimage.Options{MaxSide: 1600, NoFade: true})
			if next != nil {
				src = next
				p.assets[v.Dest] = next
				p.ready = false
				c.Invalidate()
			}
		}
		e.Center().Children(func() {
			if src != nil {
				ui.Image(c, src).Size(w, h).Fit(ui.Contain).Role(ui.RoleImage).Label(label)
			} else {
				ui.Text(c, label).TextColor(c.Theme().TextMuted).SingleLine()
			}
		})
	}})
}
