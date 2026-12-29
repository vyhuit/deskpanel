// Package diff finds the regions that changed between two frames so only those go over USB
// (a full frame costs about 1.8 s on this panel).
package diff

import (
	"bytes"
	"image"
)

// Rects returns dirty tw×th tiles of next vs prev, merged horizontally within each tile row.
// prev == nil (or a size mismatch) means everything is dirty.
func Rects(prev, next *image.RGBA, tw, th int) []image.Rectangle {
	b := next.Bounds()
	if prev == nil || prev.Bounds() != b {
		return []image.Rectangle{b}
	}
	var out []image.Rectangle
	for ty := b.Min.Y; ty < b.Max.Y; ty += th {
		y1 := min(ty+th, b.Max.Y)
		runStart := -1
		for tx := b.Min.X; tx < b.Max.X; tx += tw {
			dirty := tileDiffers(prev, next, tx, ty, min(tx+tw, b.Max.X), y1)
			if dirty && runStart < 0 {
				runStart = tx
			}
			if !dirty && runStart >= 0 {
				out = append(out, image.Rect(runStart, ty, tx, y1))
				runStart = -1
			}
		}
		if runStart >= 0 {
			out = append(out, image.Rect(runStart, ty, b.Max.X, y1))
		}
	}
	return out
}

func tileDiffers(a, b *image.RGBA, x0, y0, x1, y1 int) bool {
	for y := y0; y < y1; y++ {
		i, j := a.PixOffset(x0, y), b.PixOffset(x0, y)
		n := (x1 - x0) * 4
		if !bytes.Equal(a.Pix[i:i+n], b.Pix[j:j+n]) {
			return true
		}
	}
	return false
}
