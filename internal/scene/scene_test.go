package scene

import (
	"testing"
	"time"
)

var zone = time.FixedZone("TEST", 7*3600)

func at(h, m int) time.Time { return time.Date(2026, 11, 21, h, m, 0, 0, zone) }

func rules() Rules {
	r := DefaultRules()
	r.NightFrom, r.NightTo, r.Loc = 23*60, 7*60, zone
	return r
}

func base() Input {
	return Input{Have: true, Age: time.Minute, SinceGoodPull: 30 * time.Second, LocalTime: at(14, 0)}
}

func TestSelect_Calm(t *testing.T) {
	if k := rules().Select(base()); k != Calm {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_StaleBySourceClock(t *testing.T) {
	in := base()
	in.Age = 13 * time.Minute // the fetch just succeeded but the data says it is old
	if k := rules().Select(in); k != NoSignal {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_PullFailing13m(t *testing.T) {
	in := base()
	in.SinceGoodPull = 13 * time.Minute
	if k := rules().Select(in); k != NoSignal {
		t.Fatalf("got %v", k)
	}
}

// A network outage of a few minutes must not stay Calm (green): "can't reach the source" has its own,
// much shorter limit than "the data is old".
func TestSelect_UnreachableShowsWithin2m(t *testing.T) {
	in := base()
	in.SinceGoodPull = DefaultUnreachableAfter + time.Second
	if k := rules().Select(in); k != NoSignal {
		t.Fatalf("got %v after %v without a good fetch", k, in.SinceGoodPull)
	}
	if DefaultUnreachableAfter > 2*time.Minute {
		t.Fatalf("DefaultUnreachableAfter %v: an outage must show within 2 minutes", DefaultUnreachableAfter)
	}
}

func TestSelect_NormalPullGapIsCalm(t *testing.T) {
	in := base()
	in.SinceGoodPull = 70 * time.Second // one period + a slow fetch
	if k := rules().Select(in); k != Calm {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_NoData(t *testing.T) {
	in := base()
	in.Have = false
	if k := rules().Select(in); k != NoSignal {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_IncidentBeatsNight(t *testing.T) {
	in := base()
	in.Incident, in.LocalTime = true, at(2, 0)
	if k := rules().Select(in); k != Incident {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_NoSignalBeatsNight(t *testing.T) {
	in := base()
	in.Have, in.LocalTime = false, at(2, 0)
	if k := rules().Select(in); k != NoSignal {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_NightBoundaries(t *testing.T) {
	for _, c := range []struct {
		h, m int
		want Kind
	}{{22, 59, Calm}, {23, 0, Night}, {6, 59, Night}, {7, 0, Calm}} {
		in := base()
		in.LocalTime = at(c.h, c.m)
		if k := rules().Select(in); k != c.want {
			t.Errorf("%02d:%02d -> %v want %v", c.h, c.m, k, c.want)
		}
	}
}

func TestSelect_NightWindowInsideOneDay(t *testing.T) {
	r := rules()
	r.NightFrom, r.NightTo = 1*60, 5*60+30
	for _, c := range []struct {
		h, m int
		want Kind
	}{{0, 59, Calm}, {1, 0, Night}, {5, 29, Night}, {5, 30, Calm}, {23, 30, Calm}} {
		in := base()
		in.LocalTime = at(c.h, c.m)
		if k := r.Select(in); k != c.want {
			t.Errorf("%02d:%02d -> %v want %v", c.h, c.m, k, c.want)
		}
	}
}

func TestSelect_NightDisabledByDefault(t *testing.T) {
	in := base()
	in.LocalTime = at(2, 0)
	if k := DefaultRules().Select(in); k != Calm {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_NightUsesConfiguredZone(t *testing.T) {
	in := base()
	in.LocalTime = time.Date(2026, 11, 21, 17, 0, 0, 0, time.UTC) // 00:00 in the test zone
	if k := rules().Select(in); k != Night {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_NoSourceIsNeverNoSignalOrIncident(t *testing.T) {
	in := Input{NoSource: true, Incident: true, SinceGoodPull: time.Hour, LocalTime: at(14, 0)}
	if k := rules().Select(in); k != Calm {
		t.Fatalf("got %v", k)
	}
	in.LocalTime = at(2, 0)
	if k := rules().Select(in); k != Night {
		t.Fatalf("got %v", k)
	}
}

func TestSelect_NegativeAgeIsNotFresh(t *testing.T) {
	// generated_at in the future means a broken clock/file: don't trust it beyond the stale limit
	in := base()
	in.Age = -20 * time.Minute
	if k := rules().Select(in); k != NoSignal {
		t.Fatalf("got %v", k)
	}
}

func TestBrightness(t *testing.T) {
	r := rules()
	for k, want := range map[Kind]int{Calm: 40, Incident: 100, NoSignal: 70, Night: 5} {
		if got := r.Brightness(k); got != want {
			t.Errorf("Brightness(%v) = %d want %d", k, got, want)
		}
	}
	r.Bright = map[Kind]int{Night: 0, Calm: 60}
	if r.Brightness(Night) != 0 || r.Brightness(Calm) != 60 || r.Brightness(Incident) != 100 {
		t.Fatal("configured brightness not used")
	}
}

func TestKindStringOutOfRange(t *testing.T) {
	if Kind(-1).String() != "none" || Kind(100).String() != "none" || Calm.String() != "calm" {
		t.Fatal("String out of range must not panic")
	}
}
