package render

import "image"

// drawNight: almost black, dim clock; any incident or lost signal overrides this scene upstream.
func drawNight(img *image.RGBA, m Model) {
	fill(img, img.Bounds(), rgb(0, 0, 0))
	clock := m.Now.In(m.loc()).Format("15:04")
	text(img, Light, 64, (W-textWidth(Light, 64, clock, 0))/2, 172, rgb(0x2a, 0x30, 0x38), clock, 0)
	label := "ALL QUIET"
	if !m.HasSource {
		label = "RUNNING"
	}
	lw := textWidth(SemiBold, 10, label, 2) + 10
	x0 := (W - lw) / 2
	dot(img, float64(x0)+2.5, 193, 2.5, rgb(0x1f, 0x5a, 0x43))
	text(img, SemiBold, 10, x0+10, 197, rgb(0x1f, 0x5a, 0x43), label, 2)
}
