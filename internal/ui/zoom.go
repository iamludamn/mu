package ui

import "github.com/egoist/mygo/ui"

const actualSizeIndex = 3

var zoomFactors = [...]float32{0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2}

func clampZoomStep(step int) int {
	return min(max(step, -actualSizeIndex), len(zoomFactors)-1-actualSizeIndex)
}

// AdjustZoom moves through the window's content scales. Zero restores actual size.
func (a *App) AdjustZoom(steps int) {
	next := 0
	if steps != 0 {
		next = clampZoomStep(a.zoomStep + steps)
	}
	if next != a.zoomStep {
		a.zoomStep = next
		if a.wake != nil {
			a.wake()
		}
	}
}

func (a *App) zoomShortcuts(c *ui.Context) {
	cmd := commandKey()
	in := func() { a.AdjustZoom(1) }
	c.OnWindowShortcut(cmd, ui.KeyMinus, func() { a.AdjustZoom(-1) })
	c.OnWindowShortcut(cmd, ui.KeyEqual, in)
	c.OnWindowShortcut(cmd|ui.Shift, ui.KeyEqual, in)
	c.OnWindowShortcut(cmd, ui.Key0, func() { a.AdjustZoom(0) })
}
