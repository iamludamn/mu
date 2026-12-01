package ui

import "github.com/egoist/mygo/ui"

const actualSizeIndex = 3

var zoomFactors = [...]float32{0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2}

func clampZoomStep(step int) int {
	return min(max(step, -actualSizeIndex), len(zoomFactors)-1-actualSizeIndex)
}

// AdjustZoom moves through the window's content scales. Zero restores actual size.
func (a *App) AdjustZoom(steps int) {
	a.pinchScale = 0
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

// iPad reports the distance change since the previous two-finger move.
// Accumulate small moves even while the displayed zoom stays on one step.
func (a *App) pinchZoom(scale float32) {
	if !(scale > 0) {
		return
	}
	if a.pinchScale == 0 {
		a.pinchScale = zoomFactors[actualSizeIndex+a.zoomStep]
	}
	a.pinchScale = min(max(a.pinchScale*scale, zoomFactors[0]), zoomFactors[len(zoomFactors)-1])
	index := 0
	for index+1 < len(zoomFactors) && a.pinchScale >= (zoomFactors[index]+zoomFactors[index+1])/2 {
		index++
	}
	a.zoomStep = index - actualSizeIndex
}

func (a *App) zoomShortcuts(c *ui.Context) {
	cmd := commandKey()
	in := func() { a.AdjustZoom(1) }
	c.OnWindowShortcut(cmd, ui.KeyMinus, func() { a.AdjustZoom(-1) })
	c.OnWindowShortcut(cmd, ui.KeyEqual, in)
	c.OnWindowShortcut(cmd|ui.Shift, ui.KeyEqual, in)
	c.OnWindowShortcut(cmd, ui.Key0, func() { a.AdjustZoom(0) })
}
