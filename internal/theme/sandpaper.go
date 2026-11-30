package theme

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"sync"

	"github.com/egoist/mygo/ui"
)

const PaperTileSize = 384

func sandpaper(base ui.Color) *paperTexture {
	return &paperTexture{sync.OnceValue(func() *ui.Bitmap {
		rng := rand.New(rand.NewPCG(271, 659))
		img := image.NewRGBA(image.Rect(0, 0, PaperTileSize, PaperTileSize))
		for y := range PaperTileSize {
			for x := range PaperTileSize {
				d := int(math.Round((rng.Float64() - rng.Float64()) * 11))
				shift := func(c uint8) uint8 { return uint8(max(0, min(255, int(c)+d))) }
				img.SetRGBA(x, y, color.RGBA{shift(base.R), shift(base.G), shift(base.B), 255})
			}
		}
		return ui.NewBitmap(img)
	})}
}

type paperTexture struct{ bitmap func() *ui.Bitmap }

func (s Scheme) PaperTile() *ui.Bitmap {
	if s.texture == nil {
		return nil
	}
	return s.texture.bitmap()
}
