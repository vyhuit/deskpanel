package lcd

import (
	"image"
	"image/color"
	"testing"
)

func TestEncodeCmd(t *testing.T) {
	cases := []struct {
		c            Cmd
		x, y, ex, ey int
		want         [6]byte
	}{
		{DisplayBitmap, 0, 0, 319, 479, [6]byte{0, 0, 4, 253, 223, 197}},
		{DisplayBitmap, 10, 20, 100, 200, [6]byte{2, 129, 65, 144, 200, 197}},
		{SetBrightness, 1023, 1023, 1023, 1023, [6]byte{255, 255, 255, 255, 255, 110}},
		{Reset, 1, 2, 3, 4, [6]byte{0, 64, 32, 12, 4, 101}},
	}
	for _, c := range cases {
		if got := EncodeCmd(c.c, c.x, c.y, c.ex, c.ey); got != c.want {
			t.Errorf("EncodeCmd(%d,%d,%d,%d,%d) = %v, want %v", c.c, c.x, c.y, c.ex, c.ey, got, c.want)
		}
	}
}

func TestEncodeBrightness(t *testing.T) {
	cases := map[int][6]byte{
		25:  {47, 192, 0, 0, 0, 110},
		0:   {63, 192, 0, 0, 0, 110}, // 255 = darkest
		100: {0, 0, 0, 0, 0, 110},
	}
	for pct, want := range cases {
		if got := EncodeBrightness(pct); got != want {
			t.Errorf("EncodeBrightness(%d) = %v, want %v", pct, got, want)
		}
	}
	if EncodeBrightness(150) != EncodeBrightness(100) || EncodeBrightness(-5) != EncodeBrightness(0) {
		t.Error("brightness not clamped")
	}
}

func TestEncodeOrientationPortrait(t *testing.T) {
	want := [16]byte{0, 0, 0, 0, 0, 121, 100, 1, 64, 1, 224}
	if got := EncodeOrientationPortrait(); got != want {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestEncodeRGB565LE(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	img.Set(1, 0, color.RGBA{0, 255, 0, 255})
	img.Set(0, 1, color.RGBA{0, 0, 255, 255})
	img.Set(1, 1, color.RGBA{0x2e, 0xe5, 0x9d, 255})
	got := EncodeRGB565LE(img, image.Rect(0, 0, 2, 2))
	want := []byte{0x00, 0xF8, 0xE0, 0x07, 0x1F, 0x00, 51, 47} // row by row
	if string(got) != string(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// Landscape image L (480x320) is rotated into the 320x480 panel buffer: P(px,py) = L(py, 319-px).
func TestRotateToPanel(t *testing.T) {
	l := image.NewRGBA(image.Rect(0, 0, LW, LH))
	l.Set(0, 0, color.RGBA{1, 0, 0, 255})       // landscape top-left   -> panel (319,0)
	l.Set(0, LH-1, color.RGBA{2, 0, 0, 255})    // landscape bottom-left-> panel (0,0)
	l.Set(LW-1, LH-1, color.RGBA{3, 0, 0, 255}) // landscape bottom-right -> panel (0,479)
	p := RotateToPanel(l)
	if p.Bounds() != image.Rect(0, 0, W, H) {
		t.Fatalf("bounds %v", p.Bounds())
	}
	for _, c := range []struct {
		x, y int
		r    uint8
	}{{319, 0, 1}, {0, 0, 2}, {0, 479, 3}} {
		if got := p.RGBAAt(c.x, c.y).R; got != c.r {
			t.Errorf("panel(%d,%d).R = %d want %d", c.x, c.y, got, c.r)
		}
	}
}

func TestRectToPanel(t *testing.T) {
	// landscape rect x∈[10,20) y∈[0,5) -> panel px = 319-y ∈ (314..319], py = x ∈ [10,20)
	got := RectToPanel(image.Rect(10, 0, 20, 5))
	if want := image.Rect(315, 10, 320, 20); got != want {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := RectToPanel(image.Rect(0, 0, LW, LH)); got != image.Rect(0, 0, W, H) {
		t.Fatalf("full rect -> %v", got)
	}
}

// Flipped mount: P(px,py) = L(LW-1-py, px).
func TestMountFlip(t *testing.T) {
	m := Mount{Flip: true}
	l := image.NewRGBA(image.Rect(0, 0, LW, LH))
	l.Set(0, 0, color.RGBA{1, 0, 0, 255})       // landscape top-left     -> panel (0,479)
	l.Set(LW-1, 0, color.RGBA{2, 0, 0, 255})    // landscape top-right    -> panel (0,0)
	l.Set(LW-1, LH-1, color.RGBA{3, 0, 0, 255}) // landscape bottom-right -> panel (319,0)
	p := image.NewRGBA(image.Rect(0, 0, W, H))
	m.RotateRectInto(p, l, image.Rect(0, 0, LW, LH))
	for _, c := range []struct {
		x, y int
		r    uint8
	}{{0, 479, 1}, {0, 0, 2}, {319, 0, 3}} {
		if got := p.RGBAAt(c.x, c.y).R; got != c.r {
			t.Errorf("panel(%d,%d).R = %d want %d", c.x, c.y, got, c.r)
		}
	}
	if got, want := m.RectToPanel(image.Rect(10, 0, 20, 5)), image.Rect(0, 460, 5, 470); got != want {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := m.RectToPanel(image.Rect(0, 0, LW, LH)); got != image.Rect(0, 0, W, H) {
		t.Fatalf("full rect -> %v", got)
	}
	// a partial update lands on the same pixels as a full rotation
	l.Set(15, 3, color.RGBA{9, 0, 0, 255})
	q := image.NewRGBA(image.Rect(0, 0, W, H))
	m.RotateRectInto(q, l, image.Rect(10, 0, 20, 5))
	if q.RGBAAt(3, LW-1-15).R != 9 {
		t.Fatal("partial flipped rect misplaced")
	}
}

// The brightness scale must stay what the panel expects for every percentage:
// level = 255 - pct/100*255, truncated.
func TestEncodeBrightness_AllLevels(t *testing.T) {
	for p := 0; p <= 100; p++ {
		want := int(255 - float64(p)/100*255)
		got := EncodeBrightness(p)
		if lvl := int(got[0])<<2 | int(got[1])>>6; lvl != want {
			t.Fatalf("brightness %d%%: got level %d want %d", p, lvl, want)
		}
	}
}
