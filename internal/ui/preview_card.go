package ui

import (
	"io/fs"
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/iamludamn/mu/internal/store"
)

func (a *App) noteCard(c *ui.Context, e store.Entry, width, height float32, stamp string) {
	t := c.Theme()
	card := a.noteButton(c, e).Column().Size(width, height).Padding(11, 15, 0, 15).
		Radius(8).AlignItems(ui.Stretch).Justify(ui.Start).Clip()
	card.Children(func() {
		ui.Row(c).Height(a.layout.target(23)).Shrink(0).AlignItems(ui.Center).Children(func() {
			icon(c, cardFileIcon, 16, t.TextMuted)
			ui.Spacer(c)
			a.more(c, e, card)
		})
		ui.Text(c, e.Title()).FontSize(15).FontWeight(560).LineHeight(1.2).MaxLines(2).Shrink(0).Margin(6, 0, 0, 0)
		updated := "Updated " + stamp
		if detail := a.titleDetail(e); detail != "" {
			updated += " · " + detail
		}
		ui.Text(c, updated).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0).Margin(3, 0, 0, 0)
		if e.Preview == "" {
			return
		}
		frame := ui.Column(c).Grow(1).MinHeight(0).Margin(12, 0, 0, 0).Clip().IgnoreInput(true)
		frame.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGB(255, 255, 255), At: 0}, {Color: ui.RGB(255, 255, 255), At: .70}, {Color: ui.Transparent, At: 1},
		}})
		opts := ui.Local(frame, struct {
			path    string
			palette *ui.Theme
		}{e.Path, t}, func() *markdown.Options {
			th := markdown.DefaultTheme(t)
			th.FontSize, th.LineHeight, th.BlockSpacing = 10, 1.35, .65
			th.Text, th.QuoteText, th.Link = t.TextMuted, t.TextMuted, t.Focus
			th.QuoteBar, th.Rule, th.QuoteBarWidth = t.Border, t.Border, 1
			th.CodeColors = a.Scheme().Editor
			for i := range th.Headings {
				th.Headings[i] = markdown.HeadingStyle{Size: 1.16, Weight: 600, Color: t.Text, Top: .65, Bottom: .3}
			}
			files, dir := a.files, path.Dir(e.Path)
			return &markdown.Options{Theme: th, WrapCode: true, OnLink: func(string) {}, LoadImage: func(dest string) (ui.ImageSource, error) {
				u, err := url.Parse(dest)
				if err != nil || u.IsAbs() || u.Host != "" || path.IsAbs(u.Path) {
					return nil, fs.ErrInvalid
				}
				data, err := files.ReadImage(path.Join(dir, u.Path))
				if err != nil {
					return nil, err
				}
				if strings.EqualFold(path.Ext(u.Path), ".svg") {
					return ui.ParseSVG(data)
				}
				return ui.DecodeBitmapScaled(data, 420)
			}}
		})
		frame.Children(func() { markdown.View(c, e.Preview, *opts).FillWidth().Shrink(0) })
	})
}
