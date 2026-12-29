package render

import (
	"image"
	"testing"
)

// BenchmarkRenderInto measures per-frame cost per scene (budget: CPU avg ≤ 0.3% of one core).
func BenchmarkRenderInto(b *testing.B) {
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	for _, n := range FixtureNames() {
		m, _ := Fixture(n)
		b.Run(n, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				RenderInto(dst, m)
			}
		})
	}
}
