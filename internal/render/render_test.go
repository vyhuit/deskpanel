package render

import (
	"bytes"
	"flag"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/scene"
)

var update = flag.Bool("update", false, "rewrite golden PNGs")

func golden(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := "testdata/" + name + ".png"
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("missing golden %s (run with -update after checking the image by eye): %v", p, err)
	}
	w, err := png.Decode(bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			a := img.RGBAAt(x, y)
			br, bg, bb, _ := w.At(x, y).RGBA()
			b := [3]uint8{uint8(br >> 8), uint8(bg >> 8), uint8(bb >> 8)}
			if a.R != b[0] || a.G != b[1] || a.B != b[2] {
				t.Fatalf("%s differs at (%d,%d): got %v want %v", name, x, y, a, b)
			}
		}
	}
}

func TestRender_Golden(t *testing.T) {
	for _, n := range FixtureNames() {
		m, _ := Fixture(n)
		golden(t, n, Render(m))
	}
}

func TestRender_SizeAndDeterministic(t *testing.T) {
	for _, n := range FixtureNames() {
		m, _ := Fixture(n)
		a, b := Render(m), Render(m)
		if a.Bounds() != image.Rect(0, 0, 480, 320) {
			t.Fatalf("%s bounds %v", n, a.Bounds())
		}
		if !bytes.Equal(a.Pix, b.Pix) {
			t.Fatalf("%s not deterministic", n)
		}
	}
}

func near(c, want [3]uint8, tol int) bool {
	for i := range c {
		d := int(c[i]) - int(want[i])
		if d < -tol || d > tol {
			return false
		}
	}
	return true
}

func countColor(img *image.RGBA, r image.Rectangle, want [3]uint8) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if near([3]uint8{c.R, c.G, c.B}, want, 24) {
				n++
			}
		}
	}
	return n
}

var (
	green = [3]uint8{0x2e, 0xe5, 0x9d}
	amber = [3]uint8{0xff, 0xb0, 0x20}
)

func TestRender_NoSignalNeverSaysHealthy(t *testing.T) {
	m, _ := Fixture("nosignal")
	if m.Kind != scene.NoSignal {
		t.Fatal("fixture nosignal must be NoSignal")
	}
	if n := countColor(Render(m), image.Rect(0, 0, 480, 320), green); n > 0 {
		t.Fatalf("no-signal frame has %d 'healthy green' pixels", n)
	}
	c, _ := Fixture("calm")
	if n := countColor(Render(c), image.Rect(16, 100, 234, 200), green); n == 0 {
		t.Fatal("calm hero should carry the green accent (sanity check of the detector)")
	}
}

func TestRender_WarningIsNotGreen(t *testing.T) {
	m, _ := Fixture("warn")
	img := Render(m)
	hero := image.Rect(16, 100, 234, 190)
	if n := countColor(img, hero, green); n > 0 {
		t.Fatalf("hero with a warning has %d green pixels", n)
	}
	if countColor(img, hero, amber) == 0 {
		t.Fatal("hero with a warning must carry the amber accent")
	}
	_, tag, head, sub := heroText(m)
	if tag != "ATTENTION" || head != "1 warning" || sub != "backup: 27h ago" {
		t.Fatalf("hero text %q / %q / %q", tag, head, sub)
	}
	m.Doc.Items[4].State = feed.Warn
	if _, _, head, _ = heroText(m); head != "2 warnings" {
		t.Fatalf("head %q", head)
	}
}

func TestHeroText_CalmAndLocalOnly(t *testing.T) {
	m, _ := Fixture("calm")
	if _, tag, head, sub := heroText(m); tag != "ALL QUIET" || head != DefaultTitle || sub != "6/6 items ok" {
		t.Fatalf("calm: %q / %q / %q", tag, head, sub)
	}
	m.Title = "Home lab is fine"
	if _, _, head, _ := heroText(m); head != "Home lab is fine" {
		t.Fatalf("title not used: %q", head)
	}
	l, _ := Fixture("local")
	if _, tag, head, sub := heroText(l); tag != "RUNNING" || head != LocalTitle || sub != "local metrics only" {
		t.Fatalf("local: %q / %q / %q", tag, head, sub)
	}
}

func TestFormatDuration(t *testing.T) {
	for in, want := range map[int64]string{0: "0m", 59: "0m", 12 * 60: "12m", 5*3600 + 12*60: "5h 12m", 3*86400 + 4*3600 + 59: "3d 04h"} {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%d) = %q want %q", in, got, want)
		}
	}
}

func TestFixtureUnknown(t *testing.T) {
	if _, ok := Fixture("nope"); ok {
		t.Fatal("unknown fixture must report !ok")
	}
}

func TestRenderInto_ReusesBufferAndMatchesRender(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 480, 320))
	for i := range dst.Pix {
		dst.Pix[i] = 0xAB // garbage from a previous frame must be fully overwritten
	}
	for _, n := range FixtureNames() {
		m, _ := Fixture(n)
		RenderInto(dst, m)
		if !bytes.Equal(dst.Pix, Render(m).Pix) {
			t.Fatalf("%s: RenderInto differs from Render", n)
		}
	}
	m, _ := Fixture("calm")
	if a := testing.AllocsPerRun(3, func() { RenderInto(dst, m) }); a > 2000 {
		t.Fatalf("RenderInto allocates too much: %v allocs", a)
	}
}

func TestNoSignalText_Reasons(t *testing.T) {
	m, _ := Fixture("nosignal")
	cases := []struct {
		reason, l1, l2, detailHas string
	}{
		{ReasonStarting, "Connecting to", "the source…", "Starting up"},
		{ReasonUnreachable, "Can't reach", "the source", "Last good data 11m ago (22:13)"},
		{ReasonStale, "Source data", "is stale", "generated 3d 04h ago"},
		{ReasonBadData, "Source sent", "no usable data", "invalid"},
	}
	for _, c := range cases {
		m.Reason = c.reason
		m.DataAge = 3*24*time.Hour + 4*time.Hour
		l1, l2, d := noSignalText(m)
		if l1 != c.l1 || l2 != c.l2 || !strings.Contains(d, c.detailHas) {
			t.Errorf("%s: got %q / %q / %q", c.reason, l1, l2, d)
		}
		for _, l := range []string{l1, l2} {
			if w := textWidth(ExtraBold, 28, l, 0); w > 260 { // left column ends before the right column at x=282
				t.Errorf("%s: headline %q is %dpx wide", c.reason, l, w)
			}
		}
	}
	m.Reason, m.LastGood = ReasonUnreachable, time.Time{}
	if _, _, d := noSignalText(m); !strings.Contains(d, "No data received since start") {
		t.Errorf("never-pulled detail %q", d)
	}
}

func TestTimesFollowConfiguredZone(t *testing.T) {
	m, _ := Fixture("nosignal")
	m.Reason, m.Loc = ReasonUnreachable, time.FixedZone("X", 2*3600)
	if _, _, d := noSignalText(m); !strings.Contains(d, "(00:13)") {
		t.Fatalf("detail %q: want the time in the configured zone", d)
	}
}
