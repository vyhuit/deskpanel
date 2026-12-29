package render

import (
	"image"
	"strings"
	"testing"

	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/scene"
)

func incidentModel(n int, long bool) Model {
	m, _ := Fixture("incident")
	m.Doc.Items = []feed.Item{{Label: "fine", State: feed.OK, Value: "up"}, {Label: "slow", State: feed.Warn, Value: "900 ms"}}
	for i := 0; i < n; i++ {
		it := feed.Item{Label: "c" + strings.Repeat("x", i), State: feed.Down, Value: "exited (1)"}
		if long {
			it.Label = strings.Repeat("very-long-service-name-", 4)
		}
		m.Doc.Items = append(m.Doc.Items, it)
	}
	return m
}

func TestIncident_ListsOnlyDownItems(t *testing.T) {
	l := incidentLines(incidentModel(2, false))
	if l.count != 2 || len(l.items) != 2 || l.items[0] != "c: exited (1)" || l.items[1] != "cx: exited (1)" {
		t.Fatalf("%+v", l)
	}
}

func TestIncident_TruncatesAndCounts(t *testing.T) {
	l := incidentLines(incidentModel(7, false))
	if len(l.items) != 4 || l.more != 3 || l.count != 7 {
		t.Fatalf("items=%d more=%d count=%d", len(l.items), l.more, l.count)
	}
	l = incidentLines(incidentModel(1, true))
	if !strings.HasSuffix(l.items[0], "…") || textWidth(Regular, 11.5, l.items[0], 0) > incidentTextW {
		t.Fatalf("long line not ellipsized to width: %q", l.items[0])
	}
	_ = Render(incidentModel(7, true)) // must not panic
}

func TestIncident_NoDetails(t *testing.T) {
	l := incidentLines(incidentModel(0, false))
	if l.count != 1 || len(l.items) != 1 || l.items[0] != "details unavailable" {
		t.Fatalf("%+v", l)
	}
	m := incidentModel(0, false)
	m.Doc = nil
	_ = Render(m) // must not panic without a document
}

func TestItemLine(t *testing.T) {
	if got := itemLine(feed.Item{Label: "web", Value: "HTTP 502"}); got != "web: HTTP 502" {
		t.Fatal(got)
	}
	if got := itemLine(feed.Item{Label: "web"}); got != "web" {
		t.Fatal(got)
	}
}

var red = [3]uint8{0xff, 0x4d, 0x5e}

func TestNight_IsDarkButIncidentIsNot(t *testing.T) {
	m, _ := Fixture("night")
	img := Render(m)
	bright := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if int(img.Pix[i])+int(img.Pix[i+1])+int(img.Pix[i+2]) > 3*80 {
			bright++
		}
	}
	if bright > 0 {
		t.Fatalf("night frame has %d bright pixels", bright)
	}
	if countColor(Render(incidentModel(2, false)), image.Rect(0, 0, 200, 200), red) == 0 {
		t.Fatal("incident must show red")
	}
}

func TestFootChip_NeverOverflows(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	r := image.Rect(308, 276, 464, 308)
	footChip(img, r, "Updated ", strings.Repeat("22:23 → 22:28 ", 5), withA(cRed, 0.2))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Max.X + 1; x < W; x++ {
			if c := img.RGBAAt(x, y); c.R+c.G+c.B > 0 {
				t.Fatalf("ink outside chip at (%d,%d)", x, y)
			}
		}
	}
}

// The incident must not hide the rest of the dashboard: the clock area and the right-hand cards are
// drawn exactly as in the Calm scene, and the screen gets a red frame.
func TestIncident_KeepsDashboard(t *testing.T) {
	inc, _ := Fixture("incident")
	calm := inc
	calm.Kind = scene.Calm
	a, b := Render(inc), Render(calm)
	for _, r := range []image.Rectangle{image.Rect(14, 10, 234, 92), image.Rect(248, 14, 464, 220)} {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
					t.Fatalf("incident changed the dashboard at (%d,%d)", x, y)
				}
			}
		}
	}
	if c := a.RGBAAt(1, 160); c.R < 200 || c.G > 100 {
		t.Fatalf("no red frame: %v", c)
	}
}

// Many issues in a short box: the list ends with "+N more" and stays inside the box.
func TestIncident_FitsBox(t *testing.T) {
	m := incidentModel(9, true)
	b := incidentBox(m)
	room := incidentRoom(b)
	if room < 1 || b.Min.Y+incHeadH+20+(room-1)*incLineStep > b.Max.Y-4 {
		t.Fatalf("room %d does not fit box %v", room, b)
	}
}
