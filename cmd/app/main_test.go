package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
)

func TestPaperWindowSize(t *testing.T) {
	for _, area := range []mygo.Rectangle{
		{Width: 1920, Height: 1054}, {Width: 1366, Height: 728},
		{Width: 390, Height: 844}, {Width: 320, Height: 480},
		{Width: 3840, Height: 2160}, {},
	} {
		width, height := paperWindowSize(area)
		if width >= height || math.Abs(float64(width)-float64(height)*70/99) > 0.5 {
			t.Fatalf("work area %v produced %d × %d", area, width, height)
		}
		if area.Width > 0 && width > area.Width*9/10 || area.Height > 0 && height > area.Height*9/10 {
			t.Fatalf("window exceeds its work area %v", area)
		}
	}
}
