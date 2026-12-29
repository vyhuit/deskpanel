package render

import (
	"fmt"
	"image"
	"time"

	"github.com/vyhuit/deskpanel/internal/feed"
)

const (
	incidentMaxItems = 4
	incidentTextW    = 286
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
		l.items = append(l.items, ellipsize(Regular, 12.5, itemLine(it), incidentTextW))
	}
	return l
}

// localLine summarises this machine for the footer of the Incident and No signal scenes.
func localLine(m Model) string {
	l := m.Local
	if l.TempC <= 0 {
		return fmt.Sprintf("CPU %.0f%% · RAM %d%%", l.CPUPct, pct(l.MemUsedMB, l.MemTotalMB))
	}
	return fmt.Sprintf("CPU %.0f%% · %.0f° · RAM %d%%", l.CPUPct, l.TempC, pct(l.MemUsedMB, l.MemTotalMB))
}

func drawIncident(img *image.RGBA, m Model) {
	radialBg(img, rgb(0x3a, 0x09, 0x10), rgb(0x12, 0x04, 0x0a))
	pill(img, 16, 14, "INCIDENT", cRed)
	l := incidentLines(m)
	text(img, ExtraBold, 96, 12, 132, cRed, fmt.Sprint(l.count), 0)
	word := "issues"
	if l.count == 1 {
		word = "issue"
	}
	text(img, ExtraBold, 18, 16, 158, cText, word, 0)
	if m.Since > 0 {
		text(img, Regular, 11, 16, 175, cRedTx, fmt.Sprintf("since %s · %s", m.hhmm(time.Unix(m.Since, 0)), FormatDuration(m.SrcNow-m.Since)), 0)
	}

	sep := withA(cRed, 0.2)
	x, y := 178, 36
	for i, it := range l.items {
		if i > 0 {
			hline(img, x, 464, y-20, sep)
		}
		text(img, Regular, 12.5, x, y, cText, it, 0)
		y += 32
	}
	if l.more > 0 {
		text(img, SemiBold, 11.5, x, y, cRedTx, fmt.Sprintf("+%d more", l.more), 0)
		y += 26
	}
	if m.Doc != nil && m.Doc.Note != "" {
		hline(img, x, 464, y-18, sep)
		text(img, Regular, 11.5, x, y, cRedTx, ellipsize(Regular, 11.5, m.Doc.Note, incidentTextW), 0)
	}

	footChip(img, image.Rect(16, 276, 300, 308), "Local ", localLine(m), sep)
	upd := m.LastGood
	if m.Doc != nil && m.Doc.GeneratedAt > 0 {
		upd = time.Unix(m.Doc.GeneratedAt, 0)
	}
	if !upd.IsZero() {
		footChip(img, image.Rect(308, 276, 464, 308), "Updated ", m.hhmm(upd), sep)
	}
}
