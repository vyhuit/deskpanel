// Package render draws the 480×320 landscape scenes (pure: Model in, image out).
package render

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/local"
	"github.com/vyhuit/deskpanel/internal/scene"
)

const W, H = 480, 320

// Stopped is a render-only scene: the frame left on the panel when the service exits,
// so a frozen image is never mistaken for live data.
const Stopped = scene.Stopped

// Model is everything a frame shows.
type Model struct {
	Kind      scene.Kind
	Now       time.Time      // local clock
	Loc       *time.Location // zone the clock and times are shown in (nil = time.Local)
	Title     string         // Calm headline ("" = DefaultTitle)
	Page      Page           // layout of the Calm scene
	HasSource bool           // a status source is configured
	Doc       *feed.Doc      // nil when never received or no longer trusted
	SrcNow    int64          // "now" on the clock the document's timestamps use
	Since     int64          // since when the overall state has held (same clock as SrcNow)
	Local     local.Metrics
	RTT       time.Duration        // duration of the last fetch
	Hist      map[string][]float64 // sparkline history per metric reference, oldest first
	Probe     Probe
	LastErr   string        // short label of the last fetch error ("" if none)
	LastGood  time.Time     // local time of the last good fetch (zero = never)
	PullEvery time.Duration // how soon the next fetch is tried
	Reason    string        // why NoSignal: ReasonStarting / Unreachable / Stale / BadData
	DataAge   time.Duration // age of the last document (+ time since that fetch)
}

// Probe is the optional connectivity check shown on the No signal scene.
type Probe struct {
	Label string // "" = no probe configured
	Up    bool
	RTT   time.Duration
}

// Calm headlines when the config gives none: with a status source, and with local metrics only.
const (
	DefaultTitle = "All systems OK"
	LocalTitle   = "This machine"
)

func (m Model) loc() *time.Location {
	if m.Loc == nil {
		return time.Local
	}
	return m.Loc
}

func (m Model) hhmm(t time.Time) string { return t.In(m.loc()).Format("15:04") }

// No-signal reasons: say what is actually known, so troubleshooting starts in the right place.
const (
	ReasonStarting    = "starting"
	ReasonUnreachable = "unreachable"
	ReasonStale       = "stale"
	ReasonBadData     = "baddata"
)

// Palette.
var (
	cBg      = rgb(0x07, 0x09, 0x0c)
	cText    = rgb(0xe8, 0xea, 0xed)
	cMuted   = rgb(0x9a, 0xa3, 0xad)
	cDim     = rgb(0x8a, 0x92, 0x9c)
	cDimmer  = rgb(0x6b, 0x73, 0x7d)
	cFaint   = rgb(0x4b, 0x53, 0x5c)
	cCard    = rgb(0x0f, 0x13, 0x18)
	cCardBd  = rgb(0x1a, 0x20, 0x28)
	cChip    = rgb(0x0c, 0x10, 0x15)
	cChipBd  = rgb(0x16, 0x1c, 0x24)
	cBarBg   = rgb(0x1d, 0x24, 0x2d)
	cBlue    = rgb(0x4e, 0xa1, 0xff)
	cGreen   = rgb(0x2e, 0xe5, 0x9d)
	cAmber   = rgb(0xff, 0xb0, 0x20)
	cRed     = rgb(0xff, 0x4d, 0x5e)
	cAmberTx = rgb(0xb9, 0xa2, 0x7a)
	cRedTx   = rgb(0xb9, 0x8a, 0x90)
)

func rgb(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

func withA(c color.RGBA, a float64) color.RGBA {
	c.A = uint8(math.Round(a * 255))
	return c
}

// Render draws the frame for m into a new image.
func Render(m Model) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	RenderInto(img, m)
	return img
}

// RenderInto draws the frame for m into img (480×320), overwriting every pixel.
// The main loop alternates two buffers with it so a frame costs no 600 KB allocation.
func RenderInto(img *image.RGBA, m Model) {
	switch m.Kind {
	case Stopped:
		drawStopped(img, m)
	case scene.Incident:
		drawIncident(img, m)
	case scene.Night:
		drawNight(img, m)
	case scene.NoSignal:
		drawNoSignal(img, m)
	default:
		drawCalm(img, m)
	}
}

// ---- drawing primitives (straight-alpha "over" blending) ----

func blend(img *image.RGBA, x, y int, c color.RGBA, cov float64) {
	if x < 0 || y < 0 || x >= W || y >= H || cov <= 0 {
		return
	}
	a := float64(c.A) / 255 * math.Min(cov, 1)
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+4 : i+4]
	p[0] = uint8(math.Round(float64(c.R)*a + float64(p[0])*(1-a)))
	p[1] = uint8(math.Round(float64(c.G)*a + float64(p[1])*(1-a)))
	p[2] = uint8(math.Round(float64(c.B)*a + float64(p[2])*(1-a)))
	p[3] = 255
}

func fill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			blend(img, x, y, c, 1)
		}
	}
}

// rrCoverage is the anti-aliased coverage of pixel (x,y) inside rounded rect r with radius rad.
func rrCoverage(r image.Rectangle, rad float64, x, y int) float64 {
	px, py := float64(x)+0.5, float64(y)+0.5
	x0, y0, x1, y1 := float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)
	cx := math.Max(x0+rad, math.Min(px, x1-rad))
	cy := math.Max(y0+rad, math.Min(py, y1-rad))
	d := math.Hypot(px-cx, py-cy)
	edge := math.Min(math.Min(px-x0, x1-px), math.Min(py-y0, y1-py))
	if d == 0 {
		return math.Max(0, math.Min(1, edge+0.5))
	}
	return math.Max(0, math.Min(1, rad-d+0.5))
}

// roundRect fills r (rounded) with fillFn(x,y) colour and a 1px border.
func roundRect(img *image.RGBA, r image.Rectangle, rad float64, fillFn func(x, y int) color.RGBA, border color.RGBA) {
	inner := r.Inset(1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			co := rrCoverage(r, rad, x, y)
			if co <= 0 {
				continue
			}
			ci := rrCoverage(inner, math.Max(rad-1, 0), x, y)
			if fillFn != nil && ci > 0 {
				blend(img, x, y, fillFn(x, y), ci)
			}
			if border.A > 0 && co-ci > 0 {
				blend(img, x, y, border, co-ci)
			}
		}
	}
}

func solid(c color.RGBA) func(int, int) color.RGBA { return func(int, int) color.RGBA { return c } }

func dot(img *image.RGBA, cx, cy, rad float64, c color.RGBA) {
	for y := int(cy - rad - 1); y <= int(cy+rad+1); y++ {
		for x := int(cx - rad - 1); x <= int(cx+rad+1); x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			blend(img, x, y, c, rad-d+0.5)
		}
	}
}

func hline(img *image.RGBA, x0, x1, y int, c color.RGBA) {
	for x := x0; x < x1; x++ {
		blend(img, x, y, c, 1)
	}
}

// text draws s with its baseline at y; tracking adds px between glyphs. Returns the end x.
func text(img *image.RGBA, f family, px float64, x, y int, c color.RGBA, s string, tracking float64) int {
	fc := face(f, px)
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: fc, Dot: fixed.P(x, y)}
	if tracking == 0 {
		d.DrawString(s)
		return d.Dot.X.Round()
	}
	for _, r := range s {
		d.DrawString(string(r))
		d.Dot.X += fixed.Int26_6(tracking * 64)
	}
	return d.Dot.X.Round()
}

func textWidth(f family, px float64, s string, tracking float64) int {
	w := font.MeasureString(face(f, px), s).Round()
	return w + int(tracking*float64(utf8.RuneCountInString(s)))
}

// textRight draws s right-aligned so it ends at x.
func textRight(img *image.RGBA, f family, px float64, x, y int, c color.RGBA, s string, tracking float64) {
	text(img, f, px, x-textWidth(f, px, s, tracking), y, c, s, tracking)
}

// ellipsize shortens s with "…" so it fits maxW pixels.
func ellipsize(f family, px float64, s string, maxW int) string {
	if textWidth(f, px, s, 0) <= maxW {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 {
		rs = rs[:len(rs)-1]
		if t := string(rs) + "…"; textWidth(f, px, t, 0) <= maxW {
			return t
		}
	}
	return "…"
}

func bar(img *image.RGBA, x, y, w int, frac float64, c color.RGBA) {
	roundRect(img, image.Rect(x, y, x+w, y+3), 1.5, solid(cBarBg), color.RGBA{})
	fw := int(math.Round(math.Max(0, math.Min(1, frac)) * float64(w)))
	if fw > 0 {
		roundRect(img, image.Rect(x, y, x+max(fw, 3), y+3), 1.5, solid(c), color.RGBA{})
	}
}

// pill draws a rounded outline label like "● INCIDENT".
func pill(img *image.RGBA, x, y int, label string, c color.RGBA) {
	w := textWidth(SemiBold, 10, label, 2) + 30
	roundRect(img, image.Rect(x, y, x+w, y+20), 10, nil, withA(c, 0.5))
	dot(img, float64(x)+11, float64(y)+10, 2.5, c)
	text(img, SemiBold, 10, x+19, y+14, c, label, 2)
}

// radialBg paints the scene background: a tinted glow from the top-left fading to cBg.
func radialBg(img *image.RGBA, tint, mid color.RGBA) {
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			d := math.Hypot(float64(x)/float64(W), float64(y)/(0.9*float64(H)))
			var c color.RGBA
			switch {
			case d < 0.55:
				c = lerp(tint, mid, d/0.55)
			case d < 1:
				c = lerp(mid, cBg, (d-0.55)/0.45)
			default:
				c = cBg
			}
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
		}
	}
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	l := func(p, q uint8) uint8 { return uint8(math.Round(float64(p) + (float64(q)-float64(p))*t)) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

// ---- formatting ----

// FormatDuration renders seconds as "12m", "5h 12m" or "3d 04h".
func FormatDuration(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	d, h, m := sec/86400, sec%86400/3600, sec%3600/60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %02dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %02dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func pct(used, total int) int {
	if total <= 0 {
		return 0
	}
	return int(math.Round(float64(used) * 100 / float64(total)))
}

func drawStopped(img *image.RGBA, m Model) {
	fill(img, img.Bounds(), rgb(0, 0, 0))
	msg := "deskpanel stopped"
	text(img, SemiBold, 16, (W-textWidth(SemiBold, 16, msg, 0))/2, 150, cDimmer, msg, 0)
	sub := "since " + m.hhmm(m.Now) + " · not live"
	text(img, Regular, 11, (W-textWidth(Regular, 11, sub, 0))/2, 172, cFaint, sub, 0)
}

// ellipsizeTracked is ellipsize for text drawn with letter spacing.
func ellipsizeTracked(f family, px float64, s string, maxW int, tracking float64) string {
	if textWidth(f, px, s, tracking) <= maxW {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 {
		rs = rs[:len(rs)-1]
		if t := string(rs) + "…"; textWidth(f, px, t, tracking) <= maxW {
			return t
		}
	}
	return "…"
}
