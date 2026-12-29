// Package scene decides what the screen shows. Rule #1: never show "healthy" from data we can't vouch for.
package scene

import "time"

// Kind is one of the four scenes.
type Kind int

const (
	Calm Kind = iota
	Incident
	NoSignal
	Night
	// Stopped is not selected from data: it is the frame left on the panel when the program exits,
	// so a frozen image is never mistaken for live data.
	Stopped Kind = 100
)

func (k Kind) String() string {
	if k < 0 || int(k) >= 4 {
		return "none"
	}
	return [...]string{"calm", "incident", "nosignal", "night"}[k]
}

// Defaults.
const (
	// DefaultStaleAfter: the data itself is old (the producer stopped writing).
	DefaultStaleAfter = 12 * time.Minute
	// DefaultUnreachableAfter: no successful fetch for this long → stop showing "healthy".
	// Kept much shorter than the stale limit on purpose: with one shared limit a several-minute
	// network outage stays green. With a fetch every 60 s and a 15 s retry after a failure, one blip
	// that the retry fixes never trips this; a real outage shows in about 2 minutes at most.
	DefaultUnreachableAfter = 100 * time.Second
)

// Rules are the thresholds and the night window.
type Rules struct {
	StaleAfter       time.Duration
	UnreachableAfter time.Duration
	// Night window in minutes after local midnight; From == To disables the Night scene.
	NightFrom, NightTo int
	Loc                *time.Location // nil = time.Local
	Bright             map[Kind]int   // backlight % per scene; missing kinds use DefaultBrightness
}

// DefaultRules mirrors the defaults of the config file (no night window).
func DefaultRules() Rules {
	return Rules{StaleAfter: DefaultStaleAfter, UnreachableAfter: DefaultUnreachableAfter}
}

// Location returns the zone the clock and the night window use.
func (r Rules) Location() *time.Location {
	if r.Loc == nil {
		return time.Local
	}
	return r.Loc
}

// Input is everything Select needs.
type Input struct {
	NoSource      bool          // no status source configured: local metrics only, nothing can be stale
	Have          bool          // a valid document was received and is still trusted
	Age           time.Duration // age of the data (age at fetch + time since that fetch)
	SinceGoodPull time.Duration // monotonic time since the last successful fetch
	Incident      bool          // at least one item is down
	LocalTime     time.Time
}

// Select picks the scene. Order: NoSignal > Incident > Night > Calm.
func (r Rules) Select(in Input) Kind {
	if !in.NoSource {
		if !in.Have || in.Age > r.StaleAfter || in.Age < -r.StaleAfter || in.SinceGoodPull > r.UnreachableAfter {
			return NoSignal
		}
		if in.Incident {
			return Incident
		}
	}
	if r.night(in.LocalTime) {
		return Night
	}
	return Calm
}

func (r Rules) night(t time.Time) bool {
	if r.NightFrom == r.NightTo {
		return false
	}
	t = t.In(r.Location())
	m := t.Hour()*60 + t.Minute()
	if r.NightFrom < r.NightTo {
		return m >= r.NightFrom && m < r.NightTo
	}
	return m >= r.NightFrom || m < r.NightTo // window crosses midnight
}

// DefaultBrightness is the backlight % per scene.
func DefaultBrightness(k Kind) int {
	switch k {
	case Incident:
		return 100
	case NoSignal:
		return 70
	case Night:
		return 5
	case Stopped:
		return 20
	}
	return 40
}

// Brightness is the configured backlight % for scene k.
func (r Rules) Brightness(k Kind) int {
	if v, ok := r.Bright[k]; ok {
		return v
	}
	return DefaultBrightness(k)
}
