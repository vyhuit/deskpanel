// Package config loads the JSON config file. Every field is optional; see examples/config.json and
// the README for the reference.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/vyhuit/deskpanel/internal/render"
	"github.com/vyhuit/deskpanel/internal/scene"
)

// DefaultDevice is the stable udev name of the panel's serial port on Linux.
const DefaultDevice = "/dev/serial/by-id/usb-Turing_UsbMonitor_USB35INCHIPSV2-if00"

// Duration is a time.Duration written as a string such as "60s" or "12m".
type Duration time.Duration

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf(`durations are strings such as "60s" or "12m"`)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// Config is the whole file.
type Config struct {
	Device      string         `json:"device"`       // serial port of the panel
	Flip        bool           `json:"flip"`         // panel mounted the other way round (picture turned 180°)
	Title       string         `json:"title"`        // Calm headline
	Timezone    string         `json:"timezone"`     // IANA name; "" = the system's local zone
	Night       *Night         `json:"night"`        // dim clock-only screen during these hours
	Brightness  map[string]int `json:"brightness"`   // backlight % per scene
	Source      *Source        `json:"source"`       // status document; omitted = local metrics only
	Probe       *Probe         `json:"probe"`        // connectivity check shown on the No signal scene
	Pages       []render.Page  `json:"pages"`        // Calm layouts
	PageSeconds int            `json:"page_seconds"` // how long each page stays (several pages)
	PowerButton bool           `json:"power_button"` // short press of the case power button wakes the Night screen
	Control     *Control       `json:"control"`      // HTTP API to turn the screen on/off

	loc *time.Location
}

// Night is the window of the Night scene, as "HH:MM" local times. It may cross midnight.
type Night struct {
	From string `json:"from"`
	To   string `json:"to"`

	from, to int
}

// Source says where the status document comes from: a URL to poll or a file to read.
type Source struct {
	URL              string            `json:"url"`
	File             string            `json:"file"`
	Headers          map[string]string `json:"headers"`
	Interval         Duration          `json:"interval"`
	Timeout          Duration          `json:"timeout"`
	StaleAfter       Duration          `json:"stale_after"`
	UnreachableAfter Duration          `json:"unreachable_after"`
}

// Probe is a TCP connect test, to tell "the source is down" from "this machine is offline".
type Probe struct {
	Label string `json:"label"`
	Addr  string `json:"addr"` // host:port
}

// Control is the optional HTTP API.
type Control struct {
	Listen string   `json:"listen"` // for example "127.0.0.1:9010"
	Allow  []string `json:"allow"`  // source IPs that may use it; default loopback only
}

var brightKinds = map[string]scene.Kind{
	"calm": scene.Calm, "incident": scene.Incident, "nosignal": scene.NoSignal, "night": scene.Night, "stopped": scene.Stopped,
}

// Default is the config used without a file: local metrics only, default page, no night window.
func Default() *Config {
	c := &Config{}
	if err := c.finish(); err != nil {
		panic(err) // the defaults are valid by construction
	}
	return c
}

// Load reads and validates a config file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Parse decodes and validates a config. Unknown fields are errors, so a typo cannot silently be ignored.
func Parse(b []byte) (*Config, error) {
	c := &Config{}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("unexpected data after the config object")
	}
	if err := c.finish(); err != nil {
		return nil, err
	}
	return c, nil
}

func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("night: %q is not a time of day (want HH:MM)", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// finish fills defaults and validates.
func (c *Config) finish() error {
	if c.Device == "" {
		c.Device = DefaultDevice
	}
	c.loc = time.Local
	if c.Timezone != "" {
		l, err := time.LoadLocation(c.Timezone)
		if err != nil {
			return fmt.Errorf("timezone: %w", err)
		}
		c.loc = l
	}
	if n := c.Night; n != nil {
		var err error
		if n.from, err = parseClock(n.From); err != nil {
			return err
		}
		if n.to, err = parseClock(n.To); err != nil {
			return err
		}
		if n.from == n.to {
			return fmt.Errorf("night: from and to are the same time (leave night out to disable it)")
		}
	}
	for k, v := range c.Brightness {
		if _, ok := brightKinds[k]; !ok {
			return fmt.Errorf("brightness: unknown scene %q (want calm, incident, nosignal, night or stopped)", k)
		}
		if v < 0 || v > 100 {
			return fmt.Errorf("brightness.%s: %d is not a percentage", k, v)
		}
	}
	if s := c.Source; s != nil {
		if (s.URL == "") == (s.File == "") {
			return fmt.Errorf("source: give exactly one of url and file")
		}
		if s.URL != "" {
			u, err := url.Parse(s.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("source.url: want an http or https URL")
			}
		} else if len(s.Headers) > 0 {
			return fmt.Errorf("source.headers only apply to a url")
		}
		if s.Interval == 0 {
			s.Interval = Duration(60 * time.Second)
		}
		if s.Timeout == 0 {
			s.Timeout = Duration(10 * time.Second)
		}
		if s.StaleAfter == 0 {
			s.StaleAfter = Duration(scene.DefaultStaleAfter)
		}
		if s.UnreachableAfter == 0 {
			s.UnreachableAfter = s.Interval * 5 / 3 // 100 s for the default 60 s: one missed fetch plus its retry
		}
		switch {
		case time.Duration(s.Interval) < 5*time.Second:
			return fmt.Errorf("source.interval: at least 5s")
		case s.Timeout < 0 || s.StaleAfter < 0:
			return fmt.Errorf("source: durations cannot be negative")
		case s.UnreachableAfter <= s.Interval:
			return fmt.Errorf("source.unreachable_after must be longer than interval, or every gap between two fetches counts as an outage")
		}
	}
	if p := c.Probe; p != nil {
		if _, _, err := net.SplitHostPort(p.Addr); err != nil {
			return fmt.Errorf("probe.addr: want host:port")
		}
		if p.Label == "" {
			p.Label = "Network"
		}
		if c.Source == nil {
			return fmt.Errorf("probe: only used together with a source")
		}
	}
	if len(c.Pages) == 0 {
		c.Pages = []render.Page{render.DefaultPage()}
	}
	for i, p := range c.Pages {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("pages[%d]: %w", i, err)
		}
	}
	if c.PageSeconds == 0 {
		c.PageSeconds = 20
	}
	if c.PageSeconds < 5 {
		return fmt.Errorf("page_seconds: at least 5 (a full redraw takes about 2 s on this panel)")
	}
	if ctl := c.Control; ctl != nil {
		if _, _, err := net.SplitHostPort(ctl.Listen); err != nil {
			return fmt.Errorf("control.listen: want host:port")
		}
		if len(ctl.Allow) == 0 {
			ctl.Allow = []string{"127.0.0.1", "::1"}
		}
		for _, ip := range ctl.Allow {
			if net.ParseIP(strings.TrimSpace(ip)) == nil {
				return fmt.Errorf("control.allow: %q is not an IP address", ip)
			}
		}
	}
	return nil
}

// Rules are the scene thresholds, night window and brightness this config asks for.
func (c *Config) Rules() scene.Rules {
	r := scene.DefaultRules()
	r.Loc = c.loc
	if c.Source != nil {
		r.StaleAfter, r.UnreachableAfter = time.Duration(c.Source.StaleAfter), time.Duration(c.Source.UnreachableAfter)
	}
	if c.Night != nil {
		r.NightFrom, r.NightTo = c.Night.from, c.Night.to
	}
	r.Bright = map[scene.Kind]int{}
	for k, v := range c.Brightness {
		r.Bright[brightKinds[k]] = v
	}
	return r
}

// DiskPaths lists the extra mount points the pages refer to (disk:/path).
func (c *Config) DiskPaths() []string {
	seen := map[string]bool{}
	var out []string
	add := func(ref string) {
		if kind, arg, err := render.RefKind(ref); err == nil && kind == "disk" && arg != "" && !seen[arg] {
			seen[arg] = true
			out = append(out, arg)
		}
	}
	for _, p := range c.Pages {
		for _, r := range p.Chips {
			add(r)
		}
		for _, cd := range p.Cards {
			for _, r := range cd.Metrics {
				add(r)
			}
		}
	}
	return out
}
