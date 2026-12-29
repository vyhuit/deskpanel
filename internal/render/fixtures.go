package render

import (
	"time"

	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/local"
	"github.com/vyhuit/deskpanel/internal/scene"
)

var fixtureNames = []string{"calm", "warn", "incident", "nosignal", "night", "local", "stopped"}

// FixtureNames lists the fixtures used by the golden tests and `deskpanel --preview … --fixture`.
func FixtureNames() []string { return append([]string(nil), fixtureNames...) }

// Fixture returns a fixed, made-up Model for golden tests and previews (default page layout, UTC).
func Fixture(name string) (Model, bool) {
	now := time.Date(2026, 11, 21, 22, 24, 0, 0, time.UTC)
	src := now.Unix()
	doc := &feed.Doc{GeneratedAt: src - 60, Items: []feed.Item{
		{Label: "web", State: feed.OK, Value: "200 · 41 ms"},
		{Label: "database", State: feed.OK, Value: "up"},
		{Label: "backup", State: feed.OK, Value: "3h ago"},
		{Label: "queue", State: feed.OK, Value: "0 jobs"},
		{Label: "certs", State: feed.OK, Value: "61 days"},
		{Label: "updates", State: feed.OK, Value: "none"},
	}}
	hist := make([]float64, 288)
	for i := range hist {
		hist[i] = 0.35 + 0.25*float64((i*37)%11)/10 + 0.6*float64(max(0, 20-abs(i-200)))/20
	}
	loc := local.Metrics{CPUPct: 2, MemUsedMB: 3100, MemTotalMB: 7900, TempC: 43, DiskPct: 38, Load1: 0.4, NProc: 4, UptimeS: 3*86400 + 4*3600}
	m := Model{Kind: scene.Calm, Now: now, Loc: time.UTC, Page: DefaultPage(), HasSource: true, Doc: doc, SrcNow: src,
		Since: src - (3*86400 + 4*3600), Local: loc, RTT: 38 * time.Millisecond, Hist: map[string][]float64{"load": hist},
		Probe: Probe{Label: "Internet", Up: true, RTT: 9 * time.Millisecond}, LastGood: now, PullEvery: time.Minute}
	switch name {
	case "calm":
	case "warn":
		doc.Items[2] = feed.Item{Label: "backup", State: feed.Warn, Value: "27h ago"}
	case "incident":
		m.Kind = scene.Incident
		m.Since = now.Add(-14 * time.Minute).Unix()
		doc.Note = "alert sent 22:10"
		doc.Items[0] = feed.Item{Label: "web", State: feed.Down, Value: "HTTP 502"}
		doc.Items[3] = feed.Item{Label: "queue", State: feed.Down, Value: "worker unhealthy"}
		m.Local.CPUPct, m.Local.Load1 = 31, 1.2
	case "nosignal":
		m.Kind = scene.NoSignal
		m.Doc = nil // untrusted data is never drawn
		m.LastGood = now.Add(-11 * time.Minute)
		m.LastErr, m.PullEvery = "timeout", 15*time.Second
		m.Reason = ReasonUnreachable
	case "night":
		m.Kind = scene.Night
		m.Now = time.Date(2026, 11, 22, 2, 41, 0, 0, time.UTC)
	case "local": // no status source configured: local metrics only
		m.HasSource, m.Doc, m.Since, m.Probe = false, nil, 0, Probe{}
	case "stopped":
		m.Kind = Stopped
	default:
		return Model{}, false
	}
	return m, true
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
