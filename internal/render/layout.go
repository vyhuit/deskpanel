package render

import (
	"fmt"
	"image/color"
	"path"
	"strings"

	"github.com/vyhuit/deskpanel/internal/feed"
)

// Page is the configurable part of the Calm scene: cards on the right, chips along the bottom.
type Page struct {
	Cards []Card `json:"cards"`
	// Chips are references shown as "label ● value" (at most 6, three per row).
	// Omitted: the items of the status source, in order.
	Chips []string `json:"chips,omitempty"`
}

// Card is a titled box with up to three metric columns and an optional history line.
type Card struct {
	Title     string   `json:"title"`
	Tag       string   `json:"tag,omitempty"`       // small note at the top right
	Metrics   []string `json:"metrics"`             // 1–3 references
	Sparkline string   `json:"sparkline,omitempty"` // cpu, mem, temp, disk or load: 24 h history
}

// Layout limits.
const (
	MaxChips   = 6
	MaxMetrics = 3
	cardTop    = 14
	cardGap    = 8
	cardH      = 70
	cardHSpark = 92
	chipRow1   = 276 // bottom row
	chipRow0   = 236 // second row, used with more than three chips
)

// DefaultPage is used when the config has no pages.
func DefaultPage() Page {
	return Page{Cards: []Card{
		{Title: "SYSTEM", Tag: "local", Metrics: []string{"cpu", "mem", "temp"}, Sparkline: "load"},
		{Title: "HOST", Metrics: []string{"load", "disk", "uptime"}},
	}}
}

func (c Card) height() int {
	if c.Sparkline != "" {
		return cardHSpark
	}
	return cardH
}

// cardsBottom is the y just below the last card.
func (p Page) cardsBottom() int {
	y := cardTop - cardGap
	for _, c := range p.Cards {
		y += cardGap + c.height()
	}
	return y
}

// chipRoom is how many chips fit under this page's cards.
func (p Page) chipRoom() int {
	if p.cardsBottom() <= chipRow0-cardGap {
		return MaxChips
	}
	return MaxChips / 2
}

// RefKind returns the kind of a metric reference and its argument, or an error for an unknown one.
// Known: cpu, mem, temp, disk, disk:/mount/point, load, uptime, latency, item:<label>.
func RefKind(ref string) (kind, arg string, err error) {
	kind, arg, _ = strings.Cut(ref, ":")
	switch kind {
	case "cpu", "mem", "temp", "load", "uptime", "latency":
		if arg != "" {
			return "", "", fmt.Errorf("reference %q takes no argument", ref)
		}
	case "disk":
		if arg != "" && !strings.HasPrefix(arg, "/") {
			return "", "", fmt.Errorf("reference %q: the mount point must be an absolute path", ref)
		}
	case "item":
		if strings.TrimSpace(arg) == "" {
			return "", "", fmt.Errorf("reference %q needs a label (item:<label>)", ref)
		}
	default:
		return "", "", fmt.Errorf("unknown reference %q (want cpu, mem, temp, disk[:/path], load, uptime, latency or item:<label>)", ref)
	}
	return kind, arg, nil
}

// Validate checks references and that everything fits on the 480×320 frame.
func (p Page) Validate() error {
	if len(p.Chips) > MaxChips {
		return fmt.Errorf("%d chips: at most %d fit", len(p.Chips), MaxChips)
	}
	for _, r := range p.Chips {
		if _, _, err := RefKind(r); err != nil {
			return err
		}
	}
	for i, c := range p.Cards {
		if len(c.Metrics) == 0 || len(c.Metrics) > MaxMetrics {
			return fmt.Errorf("card %d (%q): want 1 to %d metrics, got %d", i+1, c.Title, MaxMetrics, len(c.Metrics))
		}
		for _, r := range c.Metrics {
			if _, _, err := RefKind(r); err != nil {
				return err
			}
		}
		switch c.Sparkline {
		case "", "cpu", "mem", "temp", "disk", "load":
		default:
			return fmt.Errorf("card %d (%q): sparkline %q (want cpu, mem, temp, disk or load)", i+1, c.Title, c.Sparkline)
		}
	}
	limit := chipRow1 - cardGap
	if len(p.Chips) > MaxChips/2 {
		limit = chipRow0 - cardGap
	}
	if b := p.cardsBottom(); b > limit {
		return fmt.Errorf("cards need %d px but only %d fit above the chips (a card is %d px, %d with a sparkline)", b-cardTop, limit-cardTop, cardH, cardHSpark)
	}
	return nil
}

// cell is one resolved reference.
type cell struct {
	label string
	val   string
	frac  float64    // 0..1 for the bar; < 0 = no bar
	st    feed.State // "" = no state known (no dot, dim value)
}

const noValue = "—"

func stateOf(v, warn, bad float64) feed.State {
	switch {
	case v >= bad:
		return feed.Down
	case v >= warn:
		return feed.Warn
	}
	return feed.OK
}

// cell resolves a reference against the model. Unknown or missing data yields "—", never a guess.
func (m Model) cell(ref string) cell {
	kind, arg, err := RefKind(ref)
	if err != nil {
		return cell{label: ref, val: noValue, frac: -1}
	}
	l := m.Local
	switch kind {
	case "cpu":
		return cell{"CPU", fmt.Sprintf("%.0f%%", l.CPUPct), l.CPUPct / 100, stateOf(l.CPUPct, 80, 95)}
	case "mem":
		p := float64(pct(l.MemUsedMB, l.MemTotalMB))
		return cell{"RAM", fmt.Sprintf("%.0f%%", p), p / 100, stateOf(p, 85, 95)}
	case "temp":
		if l.TempC <= 0 {
			return cell{"Temp", noValue, -1, ""}
		}
		return cell{"Temp", fmt.Sprintf("%.0f°", l.TempC), l.TempC / 100, stateOf(l.TempC, 70, 85)}
	case "disk":
		label, v, ok := "Disk", l.DiskPct, true
		if arg != "" {
			label = path.Base(arg)
			v, ok = l.Disks[arg]
		}
		if !ok {
			return cell{label, noValue, -1, ""}
		}
		return cell{label, fmt.Sprintf("%d%%", v), float64(v) / 100, stateOf(float64(v), 75, 85)}
	case "load":
		per := l.Load1 / float64(max(l.NProc, 1))
		return cell{"Load", fmt.Sprintf("%.1f", l.Load1), per, stateOf(per, 0.8, 1.2)}
	case "uptime":
		return cell{"Up", FormatDuration(l.UptimeS), -1, ""}
	case "latency":
		if !m.HasSource || m.Doc == nil {
			return cell{"Fetch", noValue, -1, ""}
		}
		return cell{"Fetch", fmt.Sprintf("%d ms", m.RTT.Milliseconds()), -1, ""}
	}
	if m.Doc != nil {
		if it, ok := m.Doc.Find(arg); ok {
			v := it.Value
			if v == "" {
				v = string(it.State)
			}
			return cell{it.Label, v, -1, it.State}
		}
	}
	return cell{arg, noValue, -1, ""}
}

// chips returns the references of the bottom chips: the configured ones, else the source's items.
func (m Model) chips() []string {
	if m.Page.Chips != nil {
		return m.Page.Chips
	}
	if m.Doc == nil {
		return nil
	}
	var refs []string
	for _, it := range m.Doc.Items {
		if len(refs) == m.Page.chipRoom() {
			break
		}
		refs = append(refs, "item:"+it.Label)
	}
	return refs
}

func stateColor(st feed.State, normal color.RGBA) color.RGBA {
	switch st {
	case feed.Down:
		return cRed
	case feed.Warn:
		return cAmber
	case feed.OK:
		return normal
	}
	return cDim
}

// sparkTop is the value at the top of a sparkline when the history stays below it.
func (m Model) sparkTop(ref string) float64 {
	if ref == "load" {
		return float64(max(m.Local.NProc, 1))
	}
	return 100
}
