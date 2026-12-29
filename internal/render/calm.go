package render

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/vyhuit/deskpanel/internal/feed"
)

func drawCalm(img *image.RGBA, m Model) {
	fill(img, img.Bounds(), cBg)
	drawDashboard(img, m, drawHero)
}

// drawDashboard draws everything the Calm scene shows except the background; hero draws the box on the
// left under the clock. The Incident scene uses the same dashboard with its own box, so an incident
// never hides the clock, the metrics or the other items (design: docs/design/incident-layout.md).
func drawDashboard(img *image.RGBA, m Model, hero func(*image.RGBA, Model)) {

	// left: clock, date
	now := m.Now.In(m.loc())
	text(img, Light, 62, 14, 62, cText, now.Format("15:04"), 0)
	text(img, SemiBold, 12, 17, 84, cDim, strings.ToUpper(now.Format("Mon · 2 Jan")), 0.6)

	hero(img, m)

	// right: cards
	y := cardTop
	for _, c := range m.Page.Cards {
		r := image.Rect(248, y, 464, y+c.height())
		card(img, r, c.Title, c.Tag)
		for i, ref := range c.Metrics {
			if i == MaxMetrics {
				break
			}
			metric(img, r, i, m.cell(ref))
		}
		if c.Sparkline != "" {
			sparkline(img, image.Rect(r.Min.X+10, r.Min.Y+64, r.Max.X-10, r.Min.Y+84), m.Hist[c.Sparkline], m.sparkTop(c.Sparkline))
		}
		y += c.height() + cardGap
	}

	// footer chips: one row of three, or two rows
	refs := m.chips()
	if len(refs) > MaxChips {
		refs = refs[:MaxChips]
	}
	top := m.chipTop()
	for i, ref := range refs {
		x := 16 + i%3*152
		chip(img, image.Rect(x, top+i/3*40, x+144, top+i/3*40+32), m.cell(ref))
	}
}

// chipTop is the y of the first row of footer chips.
func (m Model) chipTop() int {
	if n := len(m.chips()); n > MaxChips/2 {
		return chipRow0
	}
	return chipRow1
}

// heroText says what the big box on the left claims; it is only ever drawn from a trusted document.
func heroText(m Model) (accent color.RGBA, tag, head, sub string) {
	title := m.Title
	if !m.HasSource || m.Doc == nil { // nothing is being checked: do not claim that all is well
		if title == "" {
			title = LocalTitle
		}
		return cGreen, "RUNNING", title, "local metrics only"
	}
	if title == "" {
		title = DefaultTitle
	}
	total, warn := len(m.Doc.Items), m.Doc.Count(feed.Warn)
	if warn == 0 {
		return cGreen, "ALL QUIET", title, fmt.Sprintf("%d/%d items ok", m.Doc.Count(feed.OK), total)
	}
	head = fmt.Sprintf("%d warnings", warn)
	if warn == 1 {
		head = "1 warning"
	}
	for _, it := range m.Doc.Items {
		if it.State == feed.Warn {
			sub = itemLine(it)
			break
		}
	}
	return cAmber, "ATTENTION", head, sub
}

func drawHero(img *image.RGBA, m Model) {
	accent, tag, head, sub := heroText(m)
	hero := image.Rect(16, 100, 234, 190)
	roundRect(img, hero, 12, func(x, y int) color.RGBA {
		t := (float64(x-hero.Min.X)/float64(hero.Dx()) + float64(y-hero.Min.Y)/float64(hero.Dy())) / 2
		return withA(accent, 0.15-0.12*t)
	}, withA(accent, 0.28))
	dot(img, 31, 115, 2.5, accent)
	text(img, SemiBold, 10, 38, 119, accent, tag, 2)
	text(img, ExtraBold, 21, 28, 144, cText, ellipsize(ExtraBold, 21, head, hero.Dx()-24), 0)
	text(img, Regular, 11, 28, 162, cMuted, ellipsize(Regular, 11, sub, hero.Dx()-24), 0)
	if m.HasSource && m.Doc != nil && m.Since > 0 {
		x := text(img, Regular, 11, 28, 178, cMuted, "no outage for ", 0)
		text(img, SemiBold, 11, x, 178, cText, FormatDuration(m.SrcNow-m.Since), 0)
	}
}

// itemLine is the one-line form of an item: "label: value".
func itemLine(it feed.Item) string {
	if it.Value == "" {
		return it.Label
	}
	return it.Label + ": " + it.Value
}

func card(img *image.RGBA, r image.Rectangle, title, tag string) {
	roundRect(img, r, 10, solid(cCard), cCardBd)
	textRight(img, Mono, 10, r.Max.X-10, r.Min.Y+17, cFaint, tag, 0)
	room := r.Dx() - 20 - textWidth(Mono, 10, tag, 0) - 8
	text(img, SemiBold, 10, r.Min.X+10, r.Min.Y+17, cDim, ellipsizeTracked(SemiBold, 10, title, room, 1.5), 1.5)
}

// metric draws column i (0..2) of a card: label, value, bar.
func metric(img *image.RGBA, r image.Rectangle, i int, c cell) {
	colW := (r.Dx() - 20 - 16) / 3
	x := r.Min.X + 10 + i*(colW+8)
	text(img, Regular, 9, x, r.Min.Y+31, cDimmer, ellipsizeTracked(Regular, 9, strings.ToUpper(c.label), colW, 1), 1)
	text(img, MonoBold, 14, x, r.Min.Y+48, stateColor(c.st, cText), ellipsize(MonoBold, 14, c.val, colW), 0)
	if c.frac >= 0 {
		bar(img, x, r.Min.Y+53, colW, c.frac, stateColor(c.st, cBlue))
	}
}

// chip draws "label ● value" in a rounded box; the dot carries the state.
func chip(img *image.RGBA, r image.Rectangle, c cell) {
	roundRect(img, r, 8, solid(cChip), cChipBd)
	inner := r.Dx() - 18
	x := text(img, Regular, 11, r.Min.X+9, r.Min.Y+20, cMuted, ellipsize(Regular, 11, c.label, inner/2)+" ", 0)
	if c.st != "" {
		dot(img, float64(x)+3, float64(r.Min.Y)+16, 3, stateColor(c.st, cGreen))
		x += 10
	}
	text(img, SemiBold, 11, x, r.Min.Y+20, cText, ellipsize(SemiBold, 11, c.val, r.Max.X-9-x), 0)
}

// sparkline draws a history scaled to max(top, max(hist)).
func sparkline(img *image.RGBA, r image.Rectangle, hist []float64, top float64) {
	if len(hist) < 2 {
		text(img, Regular, 9, r.Min.X, r.Max.Y-5, cFaint, "history: collecting…", 0)
		return
	}
	for _, v := range hist {
		top = math.Max(top, v)
	}
	n := len(hist)
	pt := func(i int) (float64, float64) {
		x := float64(r.Min.X) + float64(i)*float64(r.Dx()-1)/float64(n-1)
		y := float64(r.Max.Y-1) - hist[i]/top*float64(r.Dy()-2)
		return x, y
	}
	for i := 1; i < n; i++ {
		x0, y0 := pt(i - 1)
		x1, y1 := pt(i)
		line(img, x0, y0, x1, y1, cBlue)
	}
}

// line draws an anti-aliased ~1.3px line.
func line(img *image.RGBA, x0, y0, x1, y1 float64, c color.RGBA) {
	steps := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0))*2) + 1
	for s := 0; s <= steps; s++ {
		t := float64(s) / float64(steps)
		dot(img, x0+(x1-x0)*t, y0+(y1-y0)*t, 0.65, c)
	}
}
