// Package lcd drives the Turing Smart Screen 3.5" (revision A, USB serial).
//
// The wire protocol (command bytes, the 6-byte header layout, the orientation packet, the inverted
// brightness scale) was learned from turing-smart-screen-python (library/lcd/lcd_comm_rev_a.py,
// https://github.com/mathoudebine/turing-smart-screen-python) and verified on hardware.
// See THIRD_PARTY.md.
package lcd

import "image"

// Panel native size (portrait) and the landscape size we render at.
const (
	W, H   = 320, 480
	LW, LH = 480, 320
)

// Cmd is a revision A command byte.
type Cmd byte

const (
	Reset          Cmd = 101
	ScreenOff      Cmd = 108
	ScreenOn       Cmd = 109
	SetBrightness  Cmd = 110
	SetOrientation Cmd = 121
	DisplayBitmap  Cmd = 197
)

// EncodeCmd builds the 6-byte command header: the four coordinates as 10-bit fields, most significant
// first, fill a 40-bit big-endian word (5 bytes), and the command byte follows.
func EncodeCmd(c Cmd, x, y, ex, ey int) [6]byte {
	var word uint64
	for _, v := range [4]int{x, y, ex, ey} {
		word = word<<10 | uint64(v)&0x3ff
	}
	var h [6]byte
	for i := 4; i >= 0; i-- {
		h[i] = byte(word)
		word >>= 8
	}
	h[5] = byte(c)
	return h
}

// EncodeBrightness converts 0..100 % to the panel's inverted scale, 0 = brightest, 255 = darkest.
// The level is 255 minus pct·255/100 rounded up (the value the panel's reference driver sends).
func EncodeBrightness(pct int) [6]byte {
	pct = max(0, min(100, pct))
	return EncodeCmd(SetBrightness, 255-(pct*255+99)/100, 0, 0, 0)
}

// EncodeOrientationPortrait is the 16-byte orientation packet for the native portrait mode.
func EncodeOrientationPortrait() [16]byte {
	var b [16]byte
	h := EncodeCmd(SetOrientation, 0, 0, 0, 0)
	copy(b[:], h[:])
	b[6] = 100 // portrait (0) + 100
	b[7], b[8], b[9], b[10] = W>>8, W&255, H>>8, H&255
	return b
}

// EncodeRGB565LE serialises rect r of img row by row as little-endian RGB565.
func EncodeRGB565LE(img *image.RGBA, r image.Rectangle) []byte {
	out := make([]byte, 0, r.Dx()*r.Dy()*2)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i := img.PixOffset(r.Min.X, y)
		for x := r.Min.X; x < r.Max.X; x++ {
			p := img.Pix[i : i+3 : i+3]
			v := uint16(p[0]>>3)<<11 | uint16(p[1]>>2)<<5 | uint16(p[2]>>3)
			out = append(out, byte(v), byte(v>>8))
			i += 4
		}
	}
	return out
}

// Mount says how the portrait panel is turned to be read in landscape.
// The zero value is the panel rotated 90° counter-clockwise: P(px,py) = L(py, LH-1-px).
// Flip is the other way round (90° clockwise, i.e. the picture turned 180°): P(px,py) = L(LW-1-py, px).
type Mount struct{ Flip bool }

// RotateToPanel maps a landscape LW×LH image onto the W×H panel buffer (default mount).
func RotateToPanel(l *image.RGBA) *image.RGBA {
	p := image.NewRGBA(image.Rect(0, 0, W, H))
	RotateRectInto(p, l, image.Rect(0, 0, LW, LH))
	return p
}

// RotateRectInto copies landscape rect lr of l into panel buffer p (default mount).
func RotateRectInto(p, l *image.RGBA, lr image.Rectangle) { Mount{}.RotateRectInto(p, l, lr) }

// RectToPanel converts a landscape rectangle to the panel rectangle covering the same pixels (default mount).
func RectToPanel(lr image.Rectangle) image.Rectangle { return Mount{}.RectToPanel(lr) }

// RotateRectInto copies landscape rect lr of l into panel buffer p (rotated).
func (m Mount) RotateRectInto(p, l *image.RGBA, lr image.Rectangle) {
	pr := m.RectToPanel(lr)
	for py := pr.Min.Y; py < pr.Max.Y; py++ {
		for px := pr.Min.X; px < pr.Max.X; px++ {
			si := l.PixOffset(py, LH-1-px)
			if m.Flip {
				si = l.PixOffset(LW-1-py, px)
			}
			di := p.PixOffset(px, py)
			copy(p.Pix[di:di+4], l.Pix[si:si+4])
		}
	}
}

// RectToPanel converts a landscape rectangle to the panel rectangle covering the same pixels.
func (m Mount) RectToPanel(lr image.Rectangle) image.Rectangle {
	if m.Flip {
		return image.Rect(lr.Min.Y, LW-lr.Max.X, lr.Max.Y, LW-lr.Min.X)
	}
	return image.Rect(LH-lr.Max.Y, lr.Min.X, LH-lr.Min.Y, lr.Max.X)
}
