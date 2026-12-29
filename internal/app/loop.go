// Package app is the main loop: gather data on a slow cadence, pick a scene, render, push only what changed.
package app

import (
	"context"
	"errors"
	"image"
	"time"

	"github.com/vyhuit/deskpanel/internal/diff"
	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/lcd"
	"github.com/vyhuit/deskpanel/internal/local"
	"github.com/vyhuit/deskpanel/internal/render"
	"github.com/vyhuit/deskpanel/internal/scene"
)

// Cadences.
const (
	DefaultPullEvery  = 60 * time.Second
	DefaultRetryEvery = 15 * time.Second // after a failed fetch: confirm or clear quickly (see scene.Rules.UnreachableAfter)
	LocalEvery        = 30 * time.Second // local metrics; a Calm frame costs about 11 ms on a small x86 CPU
	ProbeEvery        = 60 * time.Second
	WatchdogEvery     = 30 * time.Second
	HistEvery         = 5 * time.Minute
	histMax           = 288 // 24 h of 5-minute samples
	tileW, tileH      = 32, 16
)

// Display is what the loop needs from the panel.
type Display interface {
	Init() error // (re)open the port if closed; rate-limited by the display's own backoff
	Blit(img *image.RGBA, r image.Rectangle) error
	Brightness(pct int) error
	Power(on bool) error // panel on/off (manual off through the control API)
	Reconnected() bool
}

// ScreenReq asks the loop for the screen state (On == nil) or sets it (manual on/off).
// The loop answers on Reply (buffered, cap ≥ 1) after the change has been applied to the panel.
type ScreenReq struct {
	On    *bool
	Reply chan ScreenState
}

// ScreenState is what the control API reports.
type ScreenState struct {
	On      bool      `json:"on"`       // false = turned off by hand (control API or button)
	PanelOK bool      `json:"panel_ok"` // the last command to the panel succeeded
	Scene   string    `json:"scene"`    // scene shown when on (calm/incident/nosignal/night)
	Since   time.Time `json:"since"`    // last manual change (zero = since start)
	Version string    `json:"version"`
}

// Deps are injected so the loop can be tested with fakes.
type Deps struct {
	Disp  Display
	Mount lcd.Mount
	// Fetch reads the status document; nil = no status source (local metrics only).
	Fetch func(context.Context) (feed.Result, error)
	Local func() (local.Metrics, error)
	// Probe is an optional connectivity check, run only while the scene is No signal.
	Probe      func(context.Context) (bool, time.Duration)
	ProbeLabel string
	Rules      scene.Rules
	Title      string
	Pages      []render.Page // Calm layouts; empty = render.DefaultPage
	PageEvery  time.Duration // how long each page stays when there are several
	PullEvery  time.Duration // 0 = DefaultPullEvery
	RetryEvery time.Duration // 0 = DefaultRetryEvery

	Clock           func() time.Time
	Notify          func(string)
	Tick            <-chan time.Time
	Button          <-chan struct{} // optional: short presses of the case power button (internal/button)
	Log             func(format string, args ...any)
	AfterFirstFrame func()                                // optional (used by --selftest-reset)
	AfterTick       func()                                // optional test hook: one loop iteration finished
	Render          func(dst *image.RGBA, m render.Model) // optional; default render.RenderInto
	Screen          <-chan ScreenReq                      // optional: control API (internal/control)
	ScreenOff       bool                                  // start with the screen turned off (state restored from disk)
	SaveScreen      func(on bool)                         // optional: persist a manual change
	Version         string
}

type state struct {
	d          Deps
	res        feed.Result
	have       bool
	lastGood   time.Time
	lastErr    string
	since      int64 // since when the overall state has held (document clock)
	sinceInc   bool  // the overall state `since` belongs to
	sinceSet   bool
	hist       map[string][]float64
	loc        local.Metrics
	probeUp    bool
	probeRTT   time.Duration
	nextPull   time.Time
	nextLocal  time.Time
	nextHist   time.Time
	nextProbe  time.Time
	nextWd     time.Time
	kind       scene.Kind // scene picked from the data (Night even while peeking)
	shown      scene.Kind // scene drawn by the last frame() call
	page       int        // page drawn by the last frame() call
	peek       bool       // Night only: the user pressed the button to see the normal screen
	brightKind scene.Kind
	brightSet  bool
	prev       *image.RGBA // last landscape frame known to be on the panel (nil = unknown)
	panel      *image.RGBA
	bufs       [2]*image.RGBA // alternating landscape frame buffers
	cur        int
	firstFrame bool
	pulled     bool      // at least one fetch attempted
	dirty      bool      // new data since the last render
	lastMinute time.Time // minute of the last render
	blitErr    bool
	off        bool      // turned off by hand: panel dark, nothing rendered
	panelOff   bool      // the panel has accepted the off commands (re-sent after a reconnect)
	offSince   time.Time // last manual change
}

func newState(d Deps) *state {
	if d.Render == nil {
		d.Render = render.RenderInto
	}
	if d.PullEvery <= 0 {
		d.PullEvery = DefaultPullEvery
	}
	if d.RetryEvery <= 0 {
		d.RetryEvery = min(DefaultRetryEvery, d.PullEvery)
	}
	if len(d.Pages) == 0 {
		d.Pages = []render.Page{render.DefaultPage()}
	}
	if d.Rules.StaleAfter <= 0 {
		d.Rules.StaleAfter = scene.DefaultStaleAfter
	}
	if d.Rules.UnreachableAfter <= 0 {
		d.Rules.UnreachableAfter = scene.DefaultUnreachableAfter
	}
	if d.Log == nil {
		d.Log = func(string, ...any) {}
	}
	s := &state{d: d, panel: image.NewRGBA(image.Rect(0, 0, lcd.W, lcd.H)), kind: -1, shown: -1, off: d.ScreenOff, hist: map[string][]float64{}}
	for i := range s.bufs {
		s.bufs[i] = image.NewRGBA(image.Rect(0, 0, render.W, render.H))
	}
	return s
}

// Snapshot gathers once (one fetch, one read of the local metrics) and returns the frame the loop
// would draw from that. It needs no panel; `deskpanel --preview` uses it.
func Snapshot(ctx context.Context, d Deps) render.Model {
	s := newState(d)
	now := s.d.Clock()
	s.gather(ctx, now)
	return s.model(now)
}

// Run loops until ctx is cancelled, then draws a "stopped" frame and returns.
func Run(ctx context.Context, d Deps) error {
	s := newState(d)
	d = s.d
	ready := false
	var reply chan ScreenState
	// Draw an honest "connecting" frame before the first (possibly slow) fetch, so a restart never
	// leaves the previous process's last frame on the panel while we wait for the network.
	s.frame(d.Clock())
	if d.AfterTick != nil {
		d.AfterTick()
	}
	for {
		select {
		case <-ctx.Done():
			s.drawStopped()
			return nil
		case <-d.Tick:
		case <-d.Button:
			s.press()
		case r := <-d.Screen:
			if r.On != nil {
				s.setOn(*r.On, "control")
			}
			reply = r.Reply
		}
		now := d.Clock()
		s.gather(ctx, now)
		s.frame(now)
		if reply != nil {
			reply <- s.screenState()
			reply = nil
		}
		if !ready {
			d.Notify("READY=1") // ready once the loop runs, even if the USB panel is missing (no restart loop)
			ready = true
		}
		if !now.Before(s.nextWd) {
			d.Notify("WATCHDOG=1")
			s.nextWd = now.Add(WatchdogEvery)
		}
		if d.AfterTick != nil {
			d.AfterTick()
		}
	}
}

// press handles one short press of the power button: while the screen sleeps (Night) it toggles
// between the normal screen and sleep; any other time it does nothing.
func (s *state) press() {
	if s.off { // turned off by hand: a press turns it back on, any time of day
		s.setOn(true, "button")
		return
	}
	if s.kind != scene.Night {
		return
	}
	s.peek = !s.peek
	s.dirty = true
	s.d.Log("button: peek=%v", s.peek)
}

// setOn applies a manual on/off; the panel follows in the next frame().
func (s *state) setOn(on bool, by string) {
	if s.off == !on {
		return
	}
	s.off, s.offSince, s.dirty = !on, s.d.Clock(), true
	s.d.Log("screen: on=%v (by %s)", on, by)
	if s.d.SaveScreen != nil {
		s.d.SaveScreen(on)
	}
}

func (s *state) screenState() ScreenState {
	st := ScreenState{On: !s.off, Scene: s.shown.String(), Since: s.offSince, Version: s.d.Version}
	if s.off {
		st.PanelOK, st.Scene = s.panelOff, s.kind.String() // the scene it would show
	} else {
		st.PanelOK = !s.blitErr && s.prev != nil
	}
	return st
}

func (s *state) gather(ctx context.Context, now time.Time) {
	if s.d.Fetch != nil && !now.Before(s.nextPull) {
		s.nextPull = now.Add(s.d.PullEvery)
		s.dirty = true
		s.pulled = true
		res, err := s.d.Fetch(ctx)
		switch {
		case err == nil:
			s.res, s.have, s.lastGood = res, true, now
			if s.lastErr != "" {
				s.d.Log("fetch ok again")
			}
			s.lastErr = ""
			switch inc := res.Doc.Incident(); {
			case res.Doc.Since > 0: // the producer knows better (it survives our restarts)
				s.since, s.sinceInc, s.sinceSet = res.Doc.Since, inc, true
			case !s.sinceSet || inc != s.sinceInc:
				s.since, s.sinceInc, s.sinceSet = res.Ref, inc, true
			}
		default:
			s.nextPull = now.Add(s.d.RetryEvery)
			label := feed.ErrLabel(err)
			if label != s.lastErr {
				s.d.Log("fetch failed: %v", err)
			}
			s.lastErr = label
			if errors.Is(err, feed.ErrNoFile) || errors.Is(err, feed.ErrVersion) || errors.Is(err, feed.ErrBadJSON) {
				s.have = false // the source answered but has nothing we can trust
			}
		}
	}
	if !now.Before(s.nextLocal) {
		s.nextLocal = now.Add(LocalEvery)
		s.dirty = true
		if m, err := s.d.Local(); err == nil {
			s.loc = m
			if !now.Before(s.nextHist) {
				s.nextHist = now.Add(HistEvery)
				s.sample()
			}
		}
	}
	if s.d.Probe != nil && s.kind == scene.NoSignal && !now.Before(s.nextProbe) {
		s.nextProbe = now.Add(ProbeEvery)
		s.dirty = true
		s.probeUp, s.probeRTT = s.d.Probe(ctx)
	}
}

// sample appends the current value of every metric that some card draws as a sparkline.
func (s *state) sample() {
	seen := map[string]bool{}
	for _, p := range s.d.Pages {
		for _, c := range p.Cards {
			ref := c.Sparkline
			if ref == "" || seen[ref] {
				continue
			}
			seen[ref] = true
			var v float64
			switch ref {
			case "cpu":
				v = s.loc.CPUPct
			case "mem":
				if s.loc.MemTotalMB > 0 {
					v = float64(s.loc.MemUsedMB) * 100 / float64(s.loc.MemTotalMB)
				}
			case "temp":
				v = s.loc.TempC
			case "disk":
				v = float64(s.loc.DiskPct)
			case "load":
				v = s.loc.Load1
			}
			h := append(s.hist[ref], v)
			if len(h) > histMax {
				h = h[len(h)-histMax:]
			}
			s.hist[ref] = h
		}
	}
}

// pageAt is the index of the Calm page to show at time now.
func (s *state) pageAt(now time.Time) int {
	n := len(s.d.Pages)
	if n < 2 || s.d.PageEvery <= 0 {
		return 0
	}
	return int(now.Unix() / int64(s.d.PageEvery/time.Second) % int64(n))
}

func (s *state) model(now time.Time) render.Model {
	hasSource := s.d.Fetch != nil
	since := time.Duration(1<<62 - 1)
	if !s.lastGood.IsZero() {
		since = now.Sub(s.lastGood)
	}
	in := scene.Input{NoSource: !hasSource, Have: hasSource && s.have, SinceGoodPull: since, LocalTime: now}
	if in.Have {
		// total age = age when fetched + time since that fetch
		in.Age = s.res.Age + since
		in.Incident = s.res.Doc.Incident()
	}
	k := s.d.Rules.Select(in)
	if k != s.kind {
		s.d.Log("scene %v -> %v", s.kind, k)
		s.kind = k
		if k == scene.NoSignal {
			s.nextProbe = time.Time{} // diagnose immediately
		}
	}
	if k != scene.Night {
		s.peek = false // the next night starts asleep again
	}
	shown := k
	if k == scene.Night && s.peek {
		shown = scene.Calm
	}
	m := render.Model{Kind: shown, Now: now, Loc: s.d.Rules.Location(), Title: s.d.Title, Page: s.d.Pages[s.pageAt(now)],
		HasSource: hasSource, Local: s.loc, Hist: s.hist, LastErr: s.lastErr, LastGood: s.lastGood, PullEvery: s.d.PullEvery, DataAge: in.Age}
	if s.lastErr != "" {
		m.PullEvery = s.d.RetryEvery // failed fetches are retried sooner
	}
	if s.d.Probe != nil {
		m.Probe = render.Probe{Label: s.d.ProbeLabel, Up: s.probeUp, RTT: s.probeRTT}
	}
	switch {
	case !s.pulled:
		m.Reason = render.ReasonStarting
	case !in.Have && (s.lastErr == "bad data" || s.lastErr == "no file"):
		m.Reason = render.ReasonBadData
	case since > s.d.Rules.UnreachableAfter:
		m.Reason = render.ReasonUnreachable
	default:
		m.Reason = render.ReasonStale // reachable, but the data itself is old (producer dead / clock jump)
	}
	if in.Have && k != scene.NoSignal { // never hand over a document we no longer trust
		doc := s.res.Doc
		m.Doc, m.RTT, m.Since = &doc, s.res.RTT, s.since
		m.SrcNow = s.res.Ref + int64(since/time.Second)
	}
	if hasSource && m.Doc == nil && k != scene.NoSignal {
		m.Kind = scene.NoSignal // defensive: with a source, every scene but NoSignal needs data
	}
	return m
}

func (s *state) frame(now time.Time) {
	_ = s.d.Disp.Init() // reopen promptly after a reset/unplug even if nothing on screen changes
	if s.d.Disp.Reconnected() {
		s.d.Log("panel reconnected: full redraw")
		s.prev, s.brightSet, s.panelOff = nil, false, false
	}
	if s.off {
		if !s.panelOff {
			// backlight 0 as well: on some rev A units ScreenOff alone leaves a glow
			if s.d.Disp.Power(false) == nil && s.d.Disp.Brightness(0) == nil {
				s.panelOff = true
			}
			s.prev, s.brightSet = nil, false // content after power-on is unknown → full redraw
		}
		s.model(now) // keep scene tracking (logs, peek reset) honest while dark
		return
	}
	if s.panelOff {
		if s.d.Disp.Power(true) != nil {
			return // retry on the next tick; the panel stays dark rather than half-drawn
		}
		s.panelOff = false
	}
	prevKind := s.shown
	m := s.model(now)
	s.shown = m.Kind
	page := 0
	if m.Kind == scene.Calm {
		page = s.pageAt(now)
	}
	minute := now.Truncate(time.Minute)
	// render only when something visible can have changed: new data, a new minute, a scene or page
	// change, or an unknown panel state (first frame, reconnect, failed write). Idle ticks cost ~nothing.
	if !s.dirty && minute.Equal(s.lastMinute) && m.Kind == prevKind && page == s.page && s.prev != nil {
		return
	}
	s.dirty, s.lastMinute, s.page = false, minute, page
	if !s.brightSet || m.Kind != s.brightKind {
		if err := s.d.Disp.Brightness(s.d.Rules.Brightness(m.Kind)); err == nil {
			s.brightKind, s.brightSet = m.Kind, true
		}
	}
	s.push(s.renderNext(m))
}

// renderNext draws into the buffer that is not s.prev.
func (s *state) renderNext(m render.Model) *image.RGBA {
	s.cur ^= 1
	if s.bufs[s.cur] == s.prev {
		s.cur ^= 1
	}
	s.d.Render(s.bufs[s.cur], m)
	return s.bufs[s.cur]
}

// push sends the changed regions of next; on any error the panel state is unknown → next push is full.
func (s *state) push(next *image.RGBA) {
	for _, r := range diff.Rects(s.prev, next, tileW, tileH) {
		s.d.Mount.RotateRectInto(s.panel, next, r)
		if err := s.d.Disp.Blit(s.panel, s.d.Mount.RectToPanel(r)); err != nil {
			if !s.blitErr {
				s.d.Log("panel write failed: %v", err)
			}
			s.blitErr = true
			s.prev = nil
			return
		}
	}
	if s.blitErr {
		s.d.Log("panel write ok again")
	}
	s.blitErr = false
	s.prev = next
	if !s.firstFrame {
		s.firstFrame = true
		if s.d.AfterFirstFrame != nil {
			s.d.AfterFirstFrame()
		}
	}
}

func (s *state) drawStopped() {
	if s.off {
		return // stays dark: a dark panel says nothing, so it cannot lie
	}
	m := render.Model{Kind: render.Stopped, Now: s.d.Clock(), Loc: s.d.Rules.Location()}
	_ = s.d.Disp.Brightness(s.d.Rules.Brightness(render.Stopped))
	s.push(s.renderNext(m))
}
