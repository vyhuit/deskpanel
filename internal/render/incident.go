package render

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"github.com/vyhuit/deskpanel/internal/feed"
)

const (
	incidentMaxItems = 4
	incidentTextW    = 194 // incident box width minus padding
)

type incLines struct {
	items []string
	more  int
	count int
}

// incidentLines lists the items that are down.
func incidentLines(m Model) incLines {
	var down []feed.Item
	if m.Doc != nil {
		for _, it := range m.Doc.Items {
			if it.State == feed.Down {
				down = append(down, it)
			}
		}
	}
	if len(down) == 0 { // an incident without details is still an incident, never "0 issues"
		return incLines{items: []string{"details unavailable"}, count: 1}
	}
	l := incLines{count: len(down)}
	for i, it := range down {
		if i == incidentMaxItems {
			l.more = len(down) - incidentMaxItems
			break
		}
		l.items = append(l.items, ellipsize(Regular, 11.5, itemLine(it), incidentTextW))
	}
	return l
}

// localLine summarises this machine for the footer of the No signal scene.
func localLine(m Model) string {
	l := m.Local
	if l.TempC <= 0 {
		return fmt.Sprintf("CPU %.0f%% · RAM %d%%", l.CPUPct, pct(l.MemUsedMB, l.MemTotalMB))
	}
	return fmt.Sprintf("CPU %.0f%% · %.0f° · RAM %d%%", l.CPUPct, l.TempC, pct(l.MemUsedMB, l.MemTotalMB))
}

// Incident layout: the Calm dashboard stays (clock, cards, chips) and the box under the clock turns
// into the incident box, which grows down to the chips. A red frame around the whole screen makes the
// state readable from across the room. Earlier versions replaced the whole screen with the incident,
// which hid the clock and every other metric for as long as the incident lasted.
const (
	incFrame    = 3   // px, red frame around the screen
	incBoxTop   = 100 // same top as the Calm box
	incLineStep = 19
)

// incidentBox is the rectangle of the incident box for m.
func incidentBox(m Model) image.Rectangle {
	return image.Rect(16, incBoxTop, 234, m.chipTop()-10)
}

// incidentRoom is how many item lines fit in box b (the last line may become "+N more").
func incidentRoom(b image.Rectangle) int {
	return max(1, (b.Dy()-incHeadH-8)/incLineStep)
}

const incHeadH = 62 // tag + count + "since" line

func drawIncident(img *image.RGBA, m Model) {
	fill(img, img.Bounds(), cBg)
	drawDashboard(img, m, drawIncidentBox)
	// frame last so nothing covers it
	fr := withA(cRed, 0.9)
	fill(img, image.Rect(0, 0, W, incFrame), fr)
	fill(img, image.Rect(0, H-incFrame, W, H), fr)
	fill(img, image.Rect(0, 0, incFrame, H), fr)
	fill(img, image.Rect(W-incFrame, 0, W, H), fr)
}

func drawIncidentBox(img *image.RGBA, m Model) {
	b := incidentBox(m)
	roundRect(img, b, 12, func(x, y int) color.RGBA {
		t := (float64(x-b.Min.X)/float64(b.Dx()) + float64(y-b.Min.Y)/float64(b.Dy())) / 2
		return withA(cRed, 0.24-0.14*t)
	}, withA(cRed, 0.55))
	dot(img, 31, float64(b.Min.Y)+15, 2.5, cRed)
	text(img, SemiBold, 10, 38, b.Min.Y+19, cRed, "INCIDENT", 2)

	l := incidentLines(m)
	head := fmt.Sprintf("%d issues", l.count)
	if l.count == 1 {
		head = "1 issue"
	}
	text(img, ExtraBold, 21, 28, b.Min.Y+44, cText, head, 0)
	if m.Since > 0 {
		text(img, Regular, 11, 28, b.Min.Y+60, cRedTx,
			ellipsize(Regular, 11, fmt.Sprintf("since %s · %s", m.hhmm(time.Unix(m.Since, 0)), FormatDuration(m.SrcNow-m.Since)), b.Dx()-24), 0)
	}

	items, more := l.items, l.more
	room := incidentRoom(b)
	if len(items) > room { // keep the last line for the count of the rest
		more += len(items) - (room - 1)
		items = items[:room-1]
	}
	y := b.Min.Y + incHeadH + 20
	hline(img, b.Min.X+12, b.Max.X-12, y-14, withA(cRed, 0.3))
	for _, it := range items {
		text(img, Regular, 11.5, 28, y, cText, ellipsize(Regular, 11.5, it, b.Dx()-24), 0)
		y += incLineStep
	}
	if more > 0 {
		text(img, SemiBold, 11, 28, y, cRedTx, fmt.Sprintf("+%d more", more), 0)
		return
	}
	if m.Doc != nil && m.Doc.Note != "" && len(items) < room {
		text(img, Regular, 11, 28, y, cRedTx, ellipsize(Regular, 11, m.Doc.Note, b.Dx()-24), 0)
	}
}
