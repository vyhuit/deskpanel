// deskpanel shows a status panel on a 3.5" USB serial "smart screen" (Turing Smart Screen, revision A).
package main

import (
	"context"
	"flag"
	"fmt"
	"image/png"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/vyhuit/deskpanel/internal/app"
	"github.com/vyhuit/deskpanel/internal/button"
	"github.com/vyhuit/deskpanel/internal/config"
	"github.com/vyhuit/deskpanel/internal/control"
	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/lcd"
	"github.com/vyhuit/deskpanel/internal/local"
	"github.com/vyhuit/deskpanel/internal/render"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", "", "config file (JSON); without it: local metrics only, default layout")
	device := flag.String("device", "", "panel serial port (overrides the config)")
	preview := flag.String("preview", "", "render one frame to this PNG and exit (no hardware needed)")
	fixture := flag.String("fixture", "", "with --preview: draw made-up demo data instead of live data ("+strings.Join(render.FixtureNames(), ", ")+")")
	page := flag.Int("page", 1, "with --preview: which page of the config to draw")
	check := flag.Bool("check", false, "validate the config file and exit")
	selftestReset := flag.Bool("selftest-reset", false, "send RESET once after the first frame (recovery test)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	log.SetFlags(0) // journald adds timestamps
	// small, steady heap: frames are reused, so collect early rather than grow. The memory limit is
	// only a backstop: set close to the real usage, the runtime keeps scavenging and CPU use doubles.
	debug.SetGCPercent(20)
	debug.SetMemoryLimit(32 << 20)

	if *showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		log.Fatalf("unexpected argument %q", flag.Arg(0))
	}
	cfg := config.Default()
	if *cfgPath != "" {
		var err error
		if cfg, err = config.Load(*cfgPath); err != nil {
			log.Fatalf("config: %v", err)
		}
	}
	if *device != "" {
		cfg.Device = *device
	}
	if *check {
		fmt.Println("config ok")
		return
	}

	reader := &local.Reader{DiskPaths: cfg.DiskPaths()}
	deps := app.Deps{
		Mount:     lcd.Mount{Flip: cfg.Flip},
		Local:     reader.Read,
		Rules:     cfg.Rules(),
		Title:     cfg.Title,
		Pages:     cfg.Pages,
		PageEvery: time.Duration(cfg.PageSeconds) * time.Second,
		Clock:     time.Now,
		Log:       log.Printf,
		Version:   version,
	}
	src := "none"
	if s := cfg.Source; s != nil {
		f := &feed.Fetcher{URL: s.URL, File: s.File, Headers: s.Headers, Timeout: time.Duration(s.Timeout)}
		deps.Fetch, deps.PullEvery = f.Fetch, time.Duration(s.Interval)
		src = s.URL + s.File
	}
	if p := cfg.Probe; p != nil {
		deps.ProbeLabel, deps.Probe = p.Label, func(ctx context.Context) (bool, time.Duration) { return tcpProbe(ctx, p.Addr) }
	}

	if *preview != "" {
		if err := writePreview(*preview, *fixture, *page, cfg, deps, reader); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *fixture != "" {
		log.Fatal("--fixture only works together with --preview")
	}

	disp := lcd.NewDisplay(func() (lcd.Port, error) { return lcd.OpenSerial(cfg.Device) })
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	// manual on/off survives restarts when systemd gives us a state dir (StateDirectory=deskpanel)
	stateFile := ""
	if d := os.Getenv("STATE_DIRECTORY"); d != "" {
		stateFile = filepath.Join(strings.Split(d, ":")[0], "screen")
	}
	if stateFile != "" {
		if b, err := os.ReadFile(stateFile); err == nil && strings.TrimSpace(string(b)) == "off" {
			deps.ScreenOff = true
		}
	}
	screenReqs := make(chan app.ScreenReq)

	_, _ = reader.Read() // prime the CPU counters so the first shown value is a real delta
	deps.Disp = disp
	deps.Notify = app.SdNotify
	deps.Tick = ticker.C
	deps.Screen = screenReqs
	deps.SaveScreen = func(on bool) {
		if stateFile == "" {
			return // no state dir: the choice lasts until the next restart
		}
		v := "on\n"
		if !on {
			v = "off\n"
		}
		tmp := stateFile + ".tmp"
		err := os.WriteFile(tmp, []byte(v), 0o644)
		if err == nil {
			err = os.Rename(tmp, stateFile)
		}
		if err != nil {
			log.Printf("screen: save state: %v", err)
		}
	}
	if cfg.PowerButton {
		deps.Button = button.Watch(ctx, "/", log.Printf)
	}
	ctl := ""
	if c := cfg.Control; c != nil {
		allow, err := control.ParseAllow(c.Allow)
		if err != nil {
			log.Fatal(err)
		}
		ctl = c.Listen
		go control.Serve(ctx, c.Listen, control.Handler(screenReqs, allow), log.Printf)
	}
	if *selftestReset {
		deps.AfterFirstFrame = func() {
			log.Printf("selftest: sending RESET to panel")
			if err := disp.Reset(); err != nil {
				log.Printf("selftest reset: %v", err)
			}
		}
	}
	log.Printf("deskpanel %s starting (source %s, panel %s, control %q, screen off=%v, state %q)", version, src, cfg.Device, ctl, deps.ScreenOff, stateFile)
	if err := app.Run(ctx, deps); err != nil {
		log.Fatal(err)
	}
	app.SdNotify("STOPPING=1")
	log.Printf("deskpanel stopped")
	_ = os.Stdout.Sync()
}

// tcpProbe reports whether a TCP connection to addr can be opened within 3 s.
func tcpProbe(ctx context.Context, addr string) (bool, time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	t0 := time.Now()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false, 0
	}
	rtt := time.Since(t0)
	c.Close()
	return true, rtt
}

// writePreview renders one frame to a PNG: made-up data with --fixture, otherwise one live reading.
func writePreview(out, fixture string, page int, cfg *config.Config, deps app.Deps, reader *local.Reader) error {
	if page < 1 || page > len(cfg.Pages) {
		return fmt.Errorf("--page %d: the config has %d page(s)", page, len(cfg.Pages))
	}
	var m render.Model
	if fixture != "" {
		var ok bool
		if m, ok = render.Fixture(fixture); !ok {
			return fmt.Errorf("unknown fixture %q (have %s)", fixture, strings.Join(render.FixtureNames(), ", "))
		}
		m.Title = cfg.Title
	} else {
		_, _ = reader.Read() // CPU use is a delta between two readings
		time.Sleep(300 * time.Millisecond)
		m = app.Snapshot(context.Background(), deps)
	}
	m.Page = cfg.Pages[page-1]
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := png.Encode(f, render.Render(m)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
