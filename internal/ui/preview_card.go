package ui

import (
	"io/fs"
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func (a *App) noteCard(c *ui.Context, e store.Entry, width float32, stamp string) {
	t := c.Theme()
	card := a.noteButton(c, e).Column().Width(width).Shrink(0).AlignItems(ui.Stretch).Justify(ui.Start)
	card.Children(func() {
		ui.Row(c).Height(max(56, a.layout.target(29)+12)).Padding(0, 11, 0, 14).
			AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, e.Title()).FontSize(15).FontWeight(600).LineHeight(1.3).MaxLines(2).MinWidth(0).Grow(1)
			a.more(c, e)
		})
		a.notePreview(c, e)
		dir := a.titleDetail(e)
		if dir == "" {
			dir = path.Dir(e.Path)
			if dir == "." {
				dir = "Library"
			}
		}
		ui.Row(c).Height(38).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, dir).FontSize(12).TextColor(t.TextMuted).SingleLine().MinWidth(0).Grow(1)
			ui.Text(c, stamp).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
		})
	})
}

func (a *App) notePreview(c *ui.Context, e store.Entry) {
	t := c.Theme()
	frame := ui.Column(c).Height(168).Margin(0, 12).Padding(11, 12, 0, 12).AlignItems(ui.Stretch).
		Background(t.Background.Mix(t.Surface, .55)).Radius(7).Clip().IgnoreInput(true)
	if e.Preview == "" {
		return
	}
	opts := ui.Local(frame, e.Path, func() *markdown.Options {
		th := markdown.DefaultTheme(t)
		th.FontSize, th.LineHeight, th.BlockSpacing = 12, 1.5, .55
		th.Text, th.QuoteText, th.Link = t.TextMuted, t.TextMuted, t.Focus
		th.QuoteBar, th.Rule, th.QuoteBarWidth = t.Border, t.Border, 1
		th.TableHeader, th.Checkbox = t.Text.Alpha(0), t.Text
		th.CodeColors = theme.Classic.Editor
		for i := range th.Headings {
			th.Headings[i] = markdown.HeadingStyle{Size: 1.12, Weight: 600, Color: t.Text, Top: .65, Bottom: .35}
		}
		files, dir := a.files, path.Dir(e.Path)
		return &markdown.Options{
			Theme: th, WrapCode: true, OnLink: func(string) {},
			CodeBlock: func(c *ui.Context, block *markdown.CodeBlockView) {
				ui.Column(c).Padding(5, 0, 0, 0).Background(th.CodeBlockBackground).
					Radius(5).Children(func() { block.Body(c) })
			},
			LoadImage: func(dest string) (ui.ImageSource, error) {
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
			},
		}
	})
	frame.Children(func() {
		white := ui.RGB(255, 255, 255)
		ui.Column(c).Grow(1).MinHeight(0).Clip().MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: white, At: 0}, {Color: white, At: .83}, {Color: ui.Transparent, At: 1},
		}}).Children(func() { markdown.View(c, e.Preview, *opts).FillWidth().Shrink(0) })
	})
}
