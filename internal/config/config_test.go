package config

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/scene"
)

func TestDefault(t *testing.T) {
	c := Default()
	if c.Device != DefaultDevice || c.Source != nil || len(c.Pages) != 1 || c.PageSeconds != 20 {
		t.Fatalf("%+v", c)
	}
	r := c.Rules()
	if r.StaleAfter != scene.DefaultStaleAfter || r.UnreachableAfter != scene.DefaultUnreachableAfter || r.NightFrom != r.NightTo {
		t.Fatalf("%+v", r)
	}
	if r.Brightness(scene.Calm) != 40 || r.Brightness(scene.Stopped) != 20 {
		t.Fatal("default brightness")
	}
}

// The documented examples must stay valid.
func TestExamples(t *testing.T) {
	c, err := Load("../../examples/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Pages) != 2 || c.Source.URL == "" || c.Probe.Label != "Internet" || c.Control.Listen != "127.0.0.1:9010" {
		t.Fatalf("%+v", c)
	}
	r := c.Rules()
	if r.NightFrom != 23*60 || r.NightTo != 7*60 || r.Loc.String() != "Europe/Berlin" || r.UnreachableAfter != 100*time.Second {
		t.Fatalf("%+v", r)
	}
	if got := c.DiskPaths(); len(got) != 1 || got[0] != "/mnt/data" {
		t.Fatalf("disk paths %v", got)
	}
	m, err := Load("../../examples/config.minimal.json")
	if err != nil || m.Source.File == "" || time.Duration(m.Source.Interval) != time.Minute || time.Duration(m.Source.Timeout) != 10*time.Second {
		t.Fatalf("%+v %v", m, err)
	}
	b, err := os.ReadFile("../../examples/status.json")
	if err != nil {
		t.Fatal(err)
	}
	if d, err := feed.Parse(b); err != nil || len(d.Items) != 6 {
		t.Fatalf("examples/status.json: %v", err)
	}
}

func TestParse_Defaults(t *testing.T) {
	c, err := Parse([]byte(`{"source":{"url":"http://127.0.0.1:8080/s.json","interval":"30s"},"probe":{"addr":"192.0.2.1:443"},"control":{"listen":":9010"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if time.Duration(c.Source.UnreachableAfter) != 50*time.Second || c.Probe.Label != "Network" || len(c.Control.Allow) != 2 {
		t.Fatalf("%+v %+v %+v", c.Source, c.Probe, c.Control)
	}
}

func TestParse_Rejects(t *testing.T) {
	cases := map[string]string{
		`{"devcie":"/dev/ttyACM0"}`:                                           "unknown field",
		`{} {}`:                                                               "unexpected data",
		`{"timezone":"Mars/Olympus"}`:                                         "timezone",
		`{"night":{"from":"23:00","to":"7"}}`:                                 "HH:MM",
		`{"night":{"from":"07:00","to":"07:00"}}`:                             "same time",
		`{"brightness":{"calm":140}}`:                                         "percentage",
		`{"brightness":{"dusk":10}}`:                                          "unknown scene",
		`{"source":{}}`:                                                       "exactly one",
		`{"source":{"url":"http://a/b","file":"/x"}}`:                         "exactly one",
		`{"source":{"url":"ftp://a/b"}}`:                                      "http or https",
		`{"source":{"file":"/x","headers":{"A":"b"}}}`:                        "headers",
		`{"source":{"file":"/x","interval":"1s"}}`:                            "at least 5s",
		`{"source":{"file":"/x","interval":60}}`:                              "durations are strings",
		`{"source":{"file":"/x","interval":"60s","unreachable_after":"30s"}}`: "longer than interval",
		`{"probe":{"addr":"192.0.2.1:443"}}`:                                  "together with a source",
		`{"source":{"file":"/x"},"probe":{"addr":"192.0.2.1"}}`:               "host:port",
		`{"pages":[{"cards":[{"title":"X","metrics":["gpu"]}]}]}`:             "pages[0]",
		`{"page_seconds":2}`:                                                  "at least 5",
		`{"control":{"listen":"9010"}}`:                                       "host:port",
		`{"control":{"listen":":9010","allow":["localhost"]}}`:                "not an IP",
	}
	for in, want := range cases {
		if _, err := Parse([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%s) = %v, want an error containing %q", in, err, want)
		}
	}
}
