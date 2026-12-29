package diff

import (
	"image"
	"image/color"
	"testing"
)

func img() *image.RGBA { return image.NewRGBA(image.Rect(0, 0, 480, 320)) }

func TestRects_NilPrevIsFull(t *testing.T) {
	r := Rects(nil, img(), 32, 16)
	if len(r) != 1 || r[0] != image.Rect(0, 0, 480, 320) {
		t.Fatalf("got %v", r)
	}
}

func TestRects_NoChange(t *testing.T) {
	if r := Rects(img(), img(), 32, 16); len(r) != 0 {
		t.Fatalf("got %v", r)
	}
}

func TestRects_OnePixel(t *testing.T) {
	a, b := img(), img()
	b.Set(40, 20, color.RGBA{1, 2, 3, 255})
	r := Rects(a, b, 32, 16)
	if len(r) != 1 || r[0] != image.Rect(32, 16, 64, 32) {
		t.Fatalf("got %v", r)
	}
}

func TestRects_MergesAdjacentTilesInRow(t *testing.T) {
	a, b := img(), img()
	b.Set(5, 3, color.RGBA{9, 9, 9, 255})
	b.Set(40, 3, color.RGBA{9, 9, 9, 255})  // next tile, same row -> merged
	b.Set(200, 3, color.RGBA{9, 9, 9, 255}) // gap -> separate
	b.Set(5, 100, color.RGBA{9, 9, 9, 255}) // other row
	r := Rects(a, b, 32, 16)
	want := []image.Rectangle{image.Rect(0, 0, 64, 16), image.Rect(192, 0, 224, 16), image.Rect(0, 96, 32, 112)}
	if len(r) != len(want) {
		t.Fatalf("got %v", r)
	}
	for i := range want {
		if r[i] != want[i] {
			t.Fatalf("got %v want %v", r, want)
		}
	}
}

func TestRects_EdgeTilesClipped(t *testing.T) {
	a, b := img(), img()
	b.Set(479, 319, color.RGBA{1, 1, 1, 255}) // 480 = 15*32, 320 = 20*16: exact, but ensure in-bounds
	r := Rects(a, b, 32, 16)
	if len(r) != 1 || r[0] != image.Rect(448, 304, 480, 320) {
		t.Fatalf("got %v", r)
	}
	r = Rects(a, b, 50, 50) // non-dividing tile size must clip at the image edge
	if len(r) != 1 || r[0] != image.Rect(450, 300, 480, 320) {
		t.Fatalf("got %v", r)
	}
}
