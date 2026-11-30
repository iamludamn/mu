package theme

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"sync"

	"github.com/egoist/mygo/ui"
)

type PaperStock int

const (
	Plain PaperStock = iota
	Sandpaper
	Parchment
	PaperTileSize = 384
)

var PaperStocks = [...]PaperStock{Plain, Sandpaper, Parchment}

func (s PaperStock) String() string {
	return [...]string{"Plain", "Sandpaper", "Parchment"}[s]
}

func ParsePaperStock(name string) PaperStock {
	for _, s := range PaperStocks {
		if name == s.String() {
			return s
		}
	}
	return Plain
}

var paperSchemes = [...]Palette{
	Plain:     *Paper,
	Sandpaper: {Light: stockScheme(Sandpaper, false), Dark: stockScheme(Sandpaper, true)},
	Parchment: {Light: stockScheme(Parchment, false), Dark: stockScheme(Parchment, true)},
}

func (s PaperStock) Scheme(dark bool) Scheme {
	if dark {
		return paperSchemes[s].Dark
	}
	return paperSchemes[s].Light
}

func stockScheme(stock PaperStock, dark bool) Scheme {
	s := paperScheme(dark)
	if stock == Parchment {
		s.UI.Background, s.UI.Surface = ui.Hex("#F1E6CC"), ui.Hex("#E9DDC3")
		if dark {
			s.UI.Background, s.UI.Surface = ui.Hex("#302B23"), ui.Hex("#40392F")
		}
		s.UI.AccentText = s.UI.Background
	}
	// MyGo resolves zero-valued editor colors to its opaque default.
	s.Editor.Background = s.UI.Background
	s.Editor.Background.A = 0
	base := s.UI.Background
	s.texture = &paperTexture{sync.OnceValue(func() *ui.Bitmap { return stock.tile(base) })}
	return s
}

func (s PaperStock) tile(base ui.Color) *ui.Bitmap {
	const n = PaperTileSize
	rng := rand.New(rand.NewPCG(271, 659))
	grain := make([]float64, n*n)
	for i := range grain {
		grain[i] = (rng.Float64() - rng.Float64()) * 11
	}
	if s == Parchment {
		// Periodic pulp variation and short, tapered fibers wrap at the tile edges.
		for y := range n {
			for x := range n {
				u, v := float64(x)*2*math.Pi/n, float64(y)*2*math.Pi/n
				i := y*n + x
				grain[i] = grain[i]*0.26 + 2.6*math.Sin(u+math.Sin(2*v)) + 1.9*math.Sin(2*u-3*v+math.Cos(v)) + 1.2*math.Cos(4*u+5*v)
			}
		}
		for range 1500 {
			x, y := rng.Float64()*n, rng.Float64()*n
			angle := rng.Float64() * math.Pi
			dx, dy := math.Cos(angle), math.Sin(angle)*0.65
			length := 4 + rng.IntN(12)
			tone := (rng.Float64() - 0.57) * 16
			for j := range length {
				i := ((int(y)+n)%n)*n + (int(x)+n)%n
				grain[i] += tone * math.Sin(math.Pi*(float64(j)+0.5)/float64(length))
				x, y = x+dx, y+dy
			}
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for i, v := range grain {
		d := int(math.Round(max(-12, min(12, v))))
		shift := func(c uint8) uint8 { return uint8(max(0, min(255, int(c)+d))) }
		img.SetRGBA(i%n, i/n, color.RGBA{shift(base.R), shift(base.G), shift(base.B), 255})
	}
	return ui.NewBitmap(img)
}

type paperTexture struct{ bitmap func() *ui.Bitmap }

func (s Scheme) PaperTile() *ui.Bitmap {
	if s.texture == nil {
		return nil
	}
	return s.texture.bitmap()
}
