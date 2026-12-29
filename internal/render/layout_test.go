package render

import (
	"image"
	"strings"
	"testing"

	"github.com/vyhuit/deskpanel/internal/feed"
)

func TestRefKind(t *testing.T) {
	for _, ok := range []string{"cpu", "mem", "temp", "disk", "disk:/mnt/data", "load", "uptime", "latency", "item:web", "item:a:b"} {
		if _, _, err := RefKind(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "gpu", "cpu:1", "disk:data", "item:", "item: "} {
		if _, _, err := RefKind(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestPageValidate(t *testing.T) {
	if err := DefaultPage().Validate(); err != nil {
		t.Fatal(err)
	}
	plain := Card{Title: "A", Metrics: []string{"cpu"}}
	spark := Card{Title: "S", Metrics: []string{"cpu"}, Sparkline: "cpu"}
	six := []string{"cpu", "mem", "temp", "disk", "load", "uptime"}
	cases := []struct {
		name string
		p    Page
		ok   bool
	}{
		{"three plain cards, one chip row", Page{Cards: []Card{plain, plain, plain}, Chips: six[:3]}, true},
		{"three plain cards, two chip rows", Page{Cards: []Card{plain, plain, plain}, Chips: six}, false},
		{"sparkline + plain, two chip rows", Page{Cards: []Card{spark, plain}, Chips: six}, true},
		{"four cards", Page{Cards: []Card{plain, plain, plain, plain}}, false},
		{"seven chips", Page{Chips: append(append([]string{}, six...), "cpu")}, false},
		{"no metrics", Page{Cards: []Card{{Title: "X"}}}, false},
		{"four metrics", Page{Cards: []Card{{Title: "X", Metrics: []string{"cpu", "mem", "temp", "disk"}}}}, false},
		{"bad metric", Page{Cards: []Card{{Title: "X", Metrics: []string{"gpu"}}}}, false},
		{"bad chip", Page{Chips: []string{"gpu"}}, false},
		{"bad sparkline", Page{Cards: []Card{{Title: "X", Metrics: []string{"cpu"}, Sparkline: "uptime"}}}, false},
		{"empty page", Page{}, true},
	}
	for _, c := range cases {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: err=%v want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestCell(t *testing.T) {
	m, _ := Fixture("warn")
	m.Local.Disks = map[string]int{"/mnt/data": 91}
	cases := map[string]cell{
		"cpu":            {"CPU", "2%", 0.02, feed.OK},
		"mem":            {"RAM", "39%", 0.39, feed.OK},
		"temp":           {"Temp", "43°", 0.43, feed.OK},
		"disk":           {"Disk", "38%", 0.38, feed.OK},
		"disk:/mnt/data": {"data", "91%", 0.91, feed.Down},
		"disk:/mnt/none": {"none", noValue, -1, ""},
		"load":           {"Load", "0.4", 0.1, feed.OK},
		"uptime":         {"Up", "3d 04h", -1, ""},
		"latency":        {"Fetch", "38 ms", -1, ""},
		"item:backup":    {"backup", "27h ago", -1, feed.Warn},
		"item:WEB":       {"web", "200 · 41 ms", -1, feed.OK},
		"item:missing":   {"missing", noValue, -1, ""},
		"bogus":          {"bogus", noValue, -1, ""},
	}
	for ref, want := range cases {
		if got := m.cell(ref); got != want {
			t.Errorf("cell(%q) = %+v want %+v", ref, got, want)
		}
	}
	m.Local.TempC = 0 // no sensor: say so instead of "0°"
	if got := m.cell("temp"); got.val != noValue || got.st != "" {
		t.Errorf("temp without sensor: %+v", got)
	}
	m.Local.CPUPct = 85
	if got := m.cell("cpu"); got.st != feed.Warn {
		t.Errorf("cpu 85%%: %+v", got)
	}
	m.Doc.Items[0].Value = ""
	if got := m.cell("item:web"); got.val != "ok" {
		t.Errorf("empty value should fall back to the state: %+v", got)
	}
	m.Doc = nil // untrusted document: items and latency are unknown
	if got := m.cell("item:web"); got.val != noValue || got.st != "" {
		t.Errorf("item without document: %+v", got)
	}
	if got := m.cell("latency"); got.val != noValue {
		t.Errorf("latency without document: %+v", got)
	}
}

func TestChips_DefaultIsSourceItems(t *testing.T) {
	m, _ := Fixture("calm")
	if got := m.chips(); len(got) != 6 || got[0] != "item:web" || got[5] != "item:updates" {
		t.Fatalf("%v", got)
	}
	m.Page.Cards = append(m.Page.Cards, Card{Title: "X", Metrics: []string{"cpu"}}) // less room: one row only
	if got := m.chips(); len(got) != 3 {
		t.Fatalf("with three cards: %v", got)
	}
	m.Page.Chips = []string{"cpu"}
	if got := m.chips(); len(got) != 1 || got[0] != "cpu" {
		t.Fatalf("explicit chips: %v", got)
	}
	m.Page.Chips = []string{}
	if got := m.chips(); len(got) != 0 {
		t.Fatalf("explicit empty list must mean no chips: %v", got)
	}
}

// Long user text must stay inside its box: card titles, metric values, chip labels and values.
func TestCalm_LongTextStaysInItsBox(t *testing.T) {
	long := strings.Repeat("a-very-long-name ", 6)
	m, _ := Fixture("calm")
	m.Title = long
	m.Doc.Items = []feed.Item{{Label: long, State: feed.OK, Value: long}}
	m.Page = Page{
		Cards: []Card{{Title: long, Tag: "tag", Metrics: []string{"item:" + long, "cpu", "mem"}}},
		Chips: []string{"item:" + long},
	}
	img := Render(m)
	bg := img.RGBAAt(470, 150) // plain background right of the cards
	for y := 0; y < H; y++ {
		for x := 465; x < W; x++ { // right of every card and chip
			if img.RGBAAt(x, y) != bg {
				t.Fatalf("ink right of the layout at (%d,%d)", x, y)
			}
		}
	}
	for y := 100; y < 190; y++ { // gap between the hero box and the cards
		for x := 235; x < 247; x++ {
			if img.RGBAAt(x, y) != bg {
				t.Fatalf("hero text overflows at (%d,%d)", x, y)
			}
		}
	}
	chip := image.Rect(16, 276, 160, 308)
	for y := chip.Min.Y; y < chip.Max.Y; y++ {
		for x := chip.Max.X + 1; x < 240; x++ {
			if img.RGBAAt(x, y) != bg {
				t.Fatalf("chip text overflows at (%d,%d)", x, y)
			}
		}
	}
}
