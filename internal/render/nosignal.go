package render

import (
	"fmt"
	"image"
	"image/color"
	"time"
)

func drawNoSignal(img *image.RGBA, m Model) {
	radialBg(img, rgb(0x2e, 0x22, 0x05), rgb(0x0d, 0x0a, 0x04))
	pill(img, 16, 14, "NO SIGNAL", cAmber)
	l1, l2, detail := noSignalText(m)
	text(img, ExtraBold, 28, 16, 72, cText, l1, 0)
	text(img, ExtraBold, 28, 16, 103, cText, l2, 0)
	text(img, Regular, 11.5, 16, 126, cAmberTx, ellipsize(Regular, 11.5, detail, 256), 0)
	x := text(img, Regular, 11.5, 16, 142, cAmberTx, "Status unknown — ", 0)
	x = text(img, SemiBold, 11.5, x, 142, cAmber, "not", 0)
	text(img, Regular, 11.5, x, 142, cAmberTx, " assuming OK.", 0)

	// right column: what is known for sure
	sep := withA(cAmber, 0.2)
	y := 52
	row := func(title, val string) {
		hline(img, 282, 464, y, sep)
		text(img, Regular, 12.5, 282, y+20, cText, ellipsize(Regular, 12.5, title, 182), 0)
		text(img, Regular, 10.5, 282, y+35, cAmberTx, val, 0)
		y += 48
	}
	if m.Probe.Label != "" {
		v := "down"
		if m.Probe.Up {
			v = fmt.Sprintf("up · %d ms", m.Probe.RTT.Milliseconds())
		}
		row(m.Probe.Label, v)
	}
	le := m.LastErr
	if le == "" {
		le = "none"
	}
	row("Last error", le)

	footChip(img, image.Rect(16, 276, 306, 308), "Local ", localLine(m), sep)
	every := m.PullEvery
	if every == 0 {
		every = time.Minute
	}
	footChip(img, image.Rect(314, 276, 464, 308), "Retrying ", fmt.Sprintf("every %d s", int(every.Seconds())), sep)
}

// footChip is an outlined chip with a muted label and a mono value.
func footChip(img *image.RGBA, r image.Rectangle, label, val string, border color.RGBA) {
	roundRect(img, r, 8, nil, border)
	x := text(img, Regular, 11, r.Min.X+9, r.Min.Y+20, cMuted, label, 0)
	text(img, MonoBold, 11, x, r.Min.Y+20, cText, ellipsize(MonoBold, 11, val, r.Max.X-9-x), 0)
}

// noSignalText returns the two headline lines and the detail line for the No signal scene.
func noSignalText(m Model) (string, string, string) {
	switch m.Reason {
	case ReasonStarting:
		return "Connecting to", "the source…", "Starting up — no data yet."
	case ReasonStale:
		return "Source data", "is stale", fmt.Sprintf("Status generated %s ago.", FormatDuration(int64(m.DataAge/time.Second)))
	case ReasonBadData:
		return "Source sent", "no usable data", "The status document is missing or invalid."
	}
	if m.LastGood.IsZero() {
		return "Can't reach", "the source", "No data received since start."
	}
	ago := int64(m.Now.Sub(m.LastGood) / time.Second)
	return "Can't reach", "the source", fmt.Sprintf("Last good data %s ago (%s).", FormatDuration(ago), m.hhmm(m.LastGood))
}
