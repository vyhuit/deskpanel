package app

import (
	"context"
	"errors"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/vyhuit/deskpanel/internal/feed"
	"github.com/vyhuit/deskpanel/internal/lcd"
	"github.com/vyhuit/deskpanel/internal/local"
	"github.com/vyhuit/deskpanel/internal/render"
	"github.com/vyhuit/deskpanel/internal/scene"
)

type fakeDisp struct {
	mu        sync.Mutex
	rects     []image.Rectangle
	bright    []int
	reconnect bool
	fail      bool
	closed    bool // panel was reset: port closed until Init reopens it
	power     []bool
}

func (f *fakeDisp) Blit(_ *image.RGBA, r image.Rectangle) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("EIO")
	}
	f.rects = append(f.rects, r)
	return nil
}
func (f *fakeDisp) Init() error {
	if f.closed {
		f.closed, f.reconnect = false, true
	}
	return nil
}
func (f *fakeDisp) Brightness(p int) error { f.bright = append(f.bright, p); return nil }
func (f *fakeDisp) Power(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("EIO")
	}
	f.power = append(f.power, on)
	return nil
}
func (f *fakeDisp) Reconnected() bool {
	r := f.reconnect
	f.reconnect = false
	return r
}
func (f *fakeDisp) take() []image.Rectangle {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rects
	f.rects = nil
	return r
}

func area(rs []image.Rectangle) int {
	a := 0
	for _, r := range rs {
		a += r.Dx() * r.Dy()
	}
	return a
}

type harness struct {
	t           *testing.T
	disp        *fakeDisp
	now         time.Time
	tick        chan time.Time
	cancel      context.CancelFunc
	done        chan error
	pullOK      bool
	notes       []string
	ack         chan struct{}
	renders     int
	last        render.Model
	gen         func(n int64) int64 // generated_at for a given source clock
	down        bool                // the source reports one item down
	docSince    int64               // "since" given by the source (0 = none)
	noSource    bool
	pages       []render.Page
	mount       lcd.Mount
	probes      int
	pullErr     error
	block       chan struct{}
	initialArea int
	button      chan struct{}
	screen      chan ScreenReq
	saved       []bool
	startOff    bool
}

var zone = time.FixedZone("TEST", 7*3600)

// rules: defaults plus a 23:00–07:00 night window in the test zone.
var rules = func() scene.Rules {
	r := scene.DefaultRules()
	r.NightFrom, r.NightTo, r.Loc = 23*60, 7*60, zone
	return r
}()

func start(t *testing.T) *harness { return startWith(t, nil) }

func startWith(t *testing.T, setup func(*harness)) *harness {
	h := &harness{t: t, disp: &fakeDisp{}, now: time.Date(2026, 11, 21, 14, 0, 5, 0, zone), tick: make(chan time.Time), button: make(chan struct{}), screen: make(chan ScreenReq), done: make(chan error, 1), pullOK: true, ack: make(chan struct{})}
	if setup != nil {
		setup(h)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	d := Deps{
		Disp:       h.disp,
		Mount:      h.mount,
		Rules:      rules,
		Pages:      h.pages,
		PageEvery:  20 * time.Second,
		ProbeLabel: "Internet",
		Local: func() (local.Metrics, error) {
			return local.Metrics{CPUPct: 2, MemUsedMB: 700, MemTotalMB: 14336, TempC: 43}, nil
		},
		Probe:      func(context.Context) (bool, time.Duration) { h.probes++; return true, 9 * time.Millisecond },
		Clock:      func() time.Time { return h.now },
		Notify:     func(s string) { h.notes = append(h.notes, s) },
		Tick:       h.tick,
		Button:     h.button,
		Screen:     h.screen,
		ScreenOff:  h.startOff,
		SaveScreen: func(on bool) { h.saved = append(h.saved, on) },
		Log:        func(string, ...any) {},
		AfterTick:  func() { h.ack <- struct{}{} },
		Render:     func(dst *image.RGBA, m render.Model) { h.renders++; h.last = m; render.RenderInto(dst, m) },
	}
	if !h.noSource {
		d.Fetch = func(context.Context) (feed.Result, error) {
			if h.block != nil {
				<-h.block
			}
			if h.pullErr != nil {
				return feed.Result{}, h.pullErr
			}
			if !h.pullOK {
				return feed.Result{}, feed.ErrTimeout
			}
			n := h.now.Unix()
			g := n - 30
			if h.gen != nil {
				g = h.gen(n)
			}
			doc := feed.Doc{GeneratedAt: g, Since: h.docSince, Items: []feed.Item{{Label: "web", State: feed.OK, Value: "200"}, {Label: "db", State: feed.OK, Value: "up"}}}
			if h.down {
				doc.Items[0] = feed.Item{Label: "web", State: feed.Down, Value: "HTTP 502"}
			}
			return feed.Result{Doc: doc, RTT: 30 * time.Millisecond, Ref: n, Age: time.Duration(n-g) * time.Second}, nil
		}
	}
	go func() { h.done <- Run(ctx, d) }()
	<-h.ack // initial frame (before any tick or pull)
	h.initialArea = area(h.disp.take())
	return h
}

// step advances the fake clock and lets the loop process one tick.
func (h *harness) step(d time.Duration) {
	h.now = h.now.Add(d)
	h.tick <- h.now
	<-h.ack // wait until the loop finished this iteration
}

// press simulates one short press of the power button and waits for the loop to handle it.
func (h *harness) press() {
	h.button <- struct{}{}
	<-h.ack
}

func (h *harness) lastBright() int {
	b := h.disp.bright
	if len(b) == 0 {
		return -1
	}
	return b[len(b)-1]
}

func (h *harness) stop() {
	h.cancel()
	select {
	case err := <-h.done:
		if err != nil {
			h.t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		h.t.Fatal("Run did not return after cancel")
	}
}

const full = lcd.W * lcd.H

func TestLoop_FirstFrameFull(t *testing.T) {
	h := start(t)
	if h.initialArea != full {
		t.Fatalf("initial frame area %d want %d", h.initialArea, full)
	}
	h.step(0)
	h.step(time.Second)
	if b := h.disp.bright; len(b) == 0 || b[len(b)-1] != 40 {
		t.Fatalf("brightness %v", h.disp.bright)
	}
	h.stop()
	if len(h.notes) == 0 || h.notes[0] != "READY=1" {
		t.Fatalf("notes %v", h.notes)
	}
}

func TestLoop_OnlyClockChangesPerMinute(t *testing.T) {
	h := start(t)
	h.step(0)
	h.disp.take()
	h.step(55 * time.Second) // 14:01:00 -> minute flips
	a := area(h.disp.take())
	if a == 0 || a > full/5 {
		t.Fatalf("minute update area %d (want small, >0)", a)
	}
	h.stop()
}

func TestLoop_FullRedrawAfterReconnect(t *testing.T) {
	h := start(t)
	h.step(0)
	h.disp.take()
	h.disp.reconnect = true
	h.step(time.Second)
	if a := area(h.disp.take()); a != full {
		t.Fatalf("after reconnect area %d want full", a)
	}
	h.stop()
}

func TestLoop_RetriesAfterBlitError(t *testing.T) {
	h := start(t)
	h.disp.fail = true
	h.step(0)
	h.disp.fail = false
	h.step(time.Second)
	if a := area(h.disp.take()); a != full {
		t.Fatalf("after failed frame the next one must be full, got %d", a)
	}
	h.stop()
}

func TestLoop_StopFrameOnCancel(t *testing.T) {
	h := start(t)
	h.step(0)
	h.disp.take()
	h.stop()
	if a := area(h.disp.take()); a == 0 {
		t.Fatal("no stop frame drawn")
	}
}

func TestLoop_GoesNoSignalWithin2mOfFailures(t *testing.T) {
	// a network outage of several minutes must not stay Calm
	h := start(t)
	h.step(0)
	h.pullOK = false
	for i := 0; i < 12; i++ { // 2 minutes in 10 s steps
		h.step(10 * time.Second)
	}
	if h.last.Kind != scene.NoSignal || h.last.Reason != render.ReasonUnreachable {
		t.Fatalf("after 2 min of failed pulls: %v/%q, want NoSignal/unreachable", h.last.Kind, h.last.Reason)
	}
	b := h.disp.bright
	if b[len(b)-1] != rules.Brightness(scene.NoSignal) {
		t.Fatalf("brightness history %v: expected to end in NoSignal", b)
	}
	h.step(10 * time.Second)
	h.pullOK = true
	for i := 0; i < 3; i++ { // retry cadence is 15 s while failing
		h.step(10 * time.Second)
	}
	if h.last.Kind != scene.Calm {
		t.Fatalf("network back: got %v, want Calm", h.last.Kind)
	}
	h.stop()
}

func TestLoop_SingleBlipRecoveredByRetryStaysCalm(t *testing.T) {
	// one failed pull, the quick retry succeeds: no false alarm
	h := start(t)
	h.step(0)
	n0 := len(h.disp.bright) // ignore the "connecting" frame drawn at start
	h.pullOK = false
	h.step(60 * time.Second) // pull fails
	h.pullOK = true
	h.step(15 * time.Second) // quick retry succeeds
	for i := 0; i < 6; i++ {
		h.step(10 * time.Second)
	}
	for _, b := range h.disp.bright[n0:] {
		if b == rules.Brightness(scene.NoSignal) {
			t.Fatalf("a single recovered blip must not flash NoSignal: %v", h.disp.bright)
		}
	}
	h.stop()
}

func TestLoop_WatchdogPinged(t *testing.T) {
	h := start(t)
	for i := 0; i < 4; i++ {
		h.step(30 * time.Second)
	}
	h.stop()
	n := 0
	for _, s := range h.notes {
		if s == "WATCHDOG=1" {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("watchdog pings %d, notes %v", n, h.notes)
	}
}

func TestLoop_RendersOnlyWhenSomethingChanged(t *testing.T) {
	h := start(t)
	h.step(0) // 14:00:05 first frame
	base := h.renders
	for i := 0; i < 29; i++ { // 14:00:06 .. 14:00:34: nothing due (local every 30 s, pull every 60 s, same minute)
		h.step(time.Second)
	}
	if h.renders != base {
		t.Fatalf("rendered %d extra frames with nothing changed", h.renders-base)
	}
	h.step(time.Second) // 14:00:35 -> local metrics due
	if h.renders != base+1 {
		t.Fatalf("expected 1 render when local metrics refresh, got %d", h.renders-base)
	}
	h.stop()
}

func TestLoop_ReopensPanelWithoutWaitingForChanges(t *testing.T) {
	h := start(t)
	h.step(0)
	h.disp.take()
	h.disp.closed = true // e.g. after RESET: nothing on screen changes, but the panel is blank
	h.step(time.Second)
	if a := area(h.disp.take()); a != full {
		t.Fatalf("panel must be reopened and fully redrawn on the next tick, got area %d", a)
	}
	h.stop()
}

func TestLoop_FirstFrameBeforeFirstPull(t *testing.T) {
	// the fetch hangs (network down at boot): the panel must already show an honest "connecting" frame
	h := startWith(t, func(h *harness) { h.block = make(chan struct{}) })
	if h.initialArea != full {
		t.Fatalf("no frame before first pull (area %d)", h.initialArea)
	}
	if h.last.Kind != scene.NoSignal || h.last.Reason != render.ReasonStarting {
		t.Fatalf("initial model %v/%q", h.last.Kind, h.last.Reason)
	}
	close(h.block)
	h.step(0)
	h.stop()
}

func TestLoop_BadJSONGoesNoSignalImmediately(t *testing.T) {
	h := start(t)
	h.step(0)
	h.pullErr = feed.ErrBadJSON
	h.step(60 * time.Second)
	if h.last.Kind != scene.NoSignal || h.last.Reason != render.ReasonBadData {
		t.Fatalf("bad JSON: got %v/%q", h.last.Kind, h.last.Reason)
	}
	h.stop()
}

func TestLoop_StaleDataSaysStaleNotUnreachable(t *testing.T) {
	// fetches succeed but the producer stopped writing: source reachable, data 13 min old
	h := startWith(t, func(h *harness) { h.gen = func(n int64) int64 { return n - 13*60 } })
	h.step(0)
	if h.last.Kind != scene.NoSignal || h.last.Reason != render.ReasonStale {
		t.Fatalf("got %v/%q", h.last.Kind, h.last.Reason)
	}
	if h.last.DataAge < 13*time.Minute {
		t.Fatalf("DataAge %v", h.last.DataAge)
	}
	h.stop()
}

func TestLoop_UnreachableReason(t *testing.T) {
	h := start(t)
	h.step(0)
	h.pullOK = false
	for i := 0; i < 13*6; i++ { // still unreachable (not "stale") long after the data age limit too
		h.step(10 * time.Second)
	}
	if h.last.Reason != render.ReasonUnreachable {
		t.Fatalf("got %q", h.last.Reason)
	}
	h.stop()
}

func atNight(h *harness) { h.now = time.Date(2026, 11, 23, 23, 30, 5, 0, zone) }

func TestButton_NightPressShowsNormalScreenThenSleepsAgain(t *testing.T) {
	h := startWith(t, atNight)
	defer h.stop()
	h.step(time.Second)
	if h.last.Kind != scene.Night || h.lastBright() != rules.Brightness(scene.Night) {
		t.Fatalf("before press: kind %v bright %d, want night/%d", h.last.Kind, h.lastBright(), rules.Brightness(scene.Night))
	}
	h.press()
	if h.last.Kind != scene.Calm || h.lastBright() != rules.Brightness(scene.Calm) {
		t.Fatalf("after 1st press: kind %v bright %d, want calm/%d", h.last.Kind, h.lastBright(), rules.Brightness(scene.Calm))
	}
	h.step(time.Second)
	h.step(time.Second)
	if h.last.Kind != scene.Calm {
		t.Fatalf("peek must stay until the next press, got %v", h.last.Kind)
	}
	h.press()
	if h.last.Kind != scene.Night || h.lastBright() != rules.Brightness(scene.Night) {
		t.Fatalf("after 2nd press: kind %v bright %d, want night", h.last.Kind, h.lastBright())
	}
}

func TestButton_PeekDoesNotRerenderEverySecond(t *testing.T) {
	h := startWith(t, atNight)
	defer h.stop()
	h.step(time.Second)
	h.press()
	n := h.renders
	h.step(time.Second)
	h.step(time.Second)
	if h.renders != n {
		t.Fatalf("idle ticks while peeking rendered %d extra frames, want 0", h.renders-n)
	}
}

func TestButton_IgnoredWhenNotAsleep(t *testing.T) {
	h := start(t) // 14:00
	defer h.stop()
	h.step(time.Second)
	n, k := h.renders, h.last.Kind
	h.press()
	if h.renders != n || h.last.Kind != k || k != scene.Calm {
		t.Fatalf("press while awake changed the screen: renders %d→%d, kind %v→%v", n, h.renders, k, h.last.Kind)
	}
}

func TestButton_NextNightStartsAsleep(t *testing.T) {
	h := startWith(t, func(h *harness) { h.now = time.Date(2026, 11, 24, 6, 59, 0, 0, zone) })
	defer h.stop()
	h.step(time.Second)
	h.press() // peek at 06:59
	h.step(2 * time.Minute)
	if h.last.Kind != scene.Calm {
		t.Fatalf("07:01 should be calm, got %v", h.last.Kind)
	}
	h.step(16 * time.Hour) // 23:01
	if h.last.Kind != scene.Night {
		t.Fatalf("next night must start asleep (peek reset), got %v", h.last.Kind)
	}
}

// setScreen sends a control request (nil = read) and returns the loop's answer.
func (h *harness) setScreen(on *bool) ScreenState {
	r := ScreenReq{On: on, Reply: make(chan ScreenState, 1)}
	h.screen <- r
	<-h.ack
	return <-r.Reply
}

func ptr(b bool) *bool { return &b }

func TestScreen_OffDarkensAndStopsRendering(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(time.Second)
	st := h.setScreen(ptr(false))
	if st.On || !st.PanelOK || st.Scene != "calm" {
		t.Fatalf("state after off: %+v", st)
	}
	if p := h.disp.power; len(p) != 1 || p[0] {
		t.Fatalf("power cmds %v want [false]", p)
	}
	if h.lastBright() != 0 {
		t.Fatalf("brightness %d want 0", h.lastBright())
	}
	h.disp.take()
	n := h.renders
	h.step(2 * time.Minute) // new data + new minutes
	if h.renders != n || area(h.disp.take()) != 0 {
		t.Fatal("rendered while off")
	}
	if len(h.saved) != 1 || h.saved[0] {
		t.Fatalf("saved %v", h.saved)
	}
}

func TestScreen_OnPowersUpAndRedrawsFull(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(time.Second)
	h.setScreen(ptr(false))
	h.disp.take()
	st := h.setScreen(ptr(true))
	if !st.On || !st.PanelOK {
		t.Fatalf("state after on: %+v", st)
	}
	if p := h.disp.power; len(p) != 2 || !p[1] {
		t.Fatalf("power cmds %v want [false true]", p)
	}
	if a := area(h.disp.take()); a != full {
		t.Fatalf("after on area %d want full", a)
	}
	if h.lastBright() != rules.Brightness(scene.Calm) {
		t.Fatalf("brightness %d", h.lastBright())
	}
}

func TestScreen_ReadDoesNotChangeAnything(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(time.Second)
	st := h.setScreen(nil)
	if !st.On || len(h.disp.power) != 0 || len(h.saved) != 0 {
		t.Fatalf("read changed state: %+v power %v saved %v", st, h.disp.power, h.saved)
	}
}

func TestScreen_StartsOffWhenRestored(t *testing.T) {
	h := startWith(t, func(h *harness) { h.startOff = true })
	defer h.stop()
	if h.initialArea != 0 {
		t.Fatalf("drew %d px while restored off", h.initialArea)
	}
	if p := h.disp.power; len(p) != 1 || p[0] {
		t.Fatalf("power cmds %v want [false]", p)
	}
}

func TestScreen_OffResentAfterReconnect(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(time.Second)
	h.setScreen(ptr(false))
	h.disp.reconnect = true // panel was unplugged/reset: it comes back on by itself
	h.step(time.Second)
	if p := h.disp.power; len(p) != 2 || p[1] {
		t.Fatalf("power cmds %v want off re-sent", p)
	}
}

func TestScreen_OffRetriedAfterWriteError(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(time.Second)
	h.disp.fail = true
	if st := h.setScreen(ptr(false)); st.PanelOK {
		t.Fatal("panel_ok must be false when the off command failed")
	}
	h.disp.fail = false
	h.step(time.Second)
	if st := h.setScreen(nil); !st.PanelOK {
		t.Fatal("off not retried")
	}
}

func TestScreen_ButtonTurnsBackOn(t *testing.T) {
	h := start(t) // 14:00: normally the button does nothing
	defer h.stop()
	h.step(time.Second)
	h.setScreen(ptr(false))
	h.press()
	if st := h.setScreen(nil); !st.On {
		t.Fatal("button press while off must turn the screen on")
	}
}

func TestScreen_StaysDarkOnStop(t *testing.T) {
	h := start(t)
	h.step(time.Second)
	h.setScreen(ptr(false))
	h.disp.take()
	h.stop()
	if a := area(h.disp.take()); a != 0 {
		t.Fatal("stop frame drawn while off")
	}
}

func TestLoop_DownItemIsIncidentEvenAtNight(t *testing.T) {
	h := startWith(t, func(h *harness) { atNight(h); h.down = true })
	defer h.stop()
	h.step(time.Second)
	if h.last.Kind != scene.Incident || h.lastBright() != 100 {
		t.Fatalf("kind %v bright %d", h.last.Kind, h.lastBright())
	}
	h.down = false
	h.step(60 * time.Second)
	if h.last.Kind != scene.Night {
		t.Fatalf("recovered at night: %v", h.last.Kind)
	}
}

func TestLoop_SinceTrackedLocallyAndFromSource(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(0)
	t0 := h.now.Unix()
	if h.last.Since != t0 {
		t.Fatalf("since %d want first fetch %d", h.last.Since, t0)
	}
	h.step(60 * time.Second)
	if h.last.Since != t0 || h.last.SrcNow != h.now.Unix() {
		t.Fatalf("same state must keep since: %d (src now %d)", h.last.Since, h.last.SrcNow)
	}
	h.down = true
	h.step(60 * time.Second)
	if h.last.Since != h.now.Unix() {
		t.Fatalf("state change must restart since: %d", h.last.Since)
	}
	h.docSince = 12345
	h.step(60 * time.Second)
	if h.last.Since != 12345 {
		t.Fatalf("the source's own since wins: %d", h.last.Since)
	}
}

func TestLoop_MissingFileIsBadDataAtOnce(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(0)
	h.pullErr = feed.ErrNoFile
	h.step(60 * time.Second)
	if h.last.Kind != scene.NoSignal || h.last.Reason != render.ReasonBadData || h.last.Doc != nil {
		t.Fatalf("got %v/%q doc=%v", h.last.Kind, h.last.Reason, h.last.Doc)
	}
}

func TestLoop_NoSignalDrawsNoDocumentAndProbes(t *testing.T) {
	h := start(t)
	defer h.stop()
	h.step(0)
	p0 := h.probes // it may run once while the first fetch is still pending
	for i := 0; i < 12; i++ {
		h.step(10 * time.Second)
	}
	if h.probes != p0 {
		t.Fatal("the probe must not run while the source answers")
	}
	h.pullOK = false
	for i := 0; i < 13; i++ {
		h.step(10 * time.Second)
	}
	if h.last.Kind != scene.NoSignal || h.last.Doc != nil {
		t.Fatalf("untrusted document handed to the renderer: %v %v", h.last.Kind, h.last.Doc)
	}
	if h.probes == 0 || h.last.Probe.Label != "Internet" || !h.last.Probe.Up {
		t.Fatalf("probe: %d runs, %+v", h.probes, h.last.Probe)
	}
}

func TestLoop_NoSourceIsCalmWithLocalMetricsOnly(t *testing.T) {
	h := startWith(t, func(h *harness) { h.noSource = true })
	defer h.stop()
	h.step(0)
	for i := 0; i < 30; i++ {
		h.step(10 * time.Second)
	}
	if h.last.Kind != scene.Calm || h.last.HasSource || h.last.Doc != nil || h.last.Local.TempC != 43 {
		t.Fatalf("%v hasSource=%v", h.last.Kind, h.last.HasSource)
	}
}

func TestLoop_PagesRotate(t *testing.T) {
	a := render.Page{Cards: []render.Card{{Title: "A", Metrics: []string{"cpu"}, Sparkline: "cpu"}}}
	b := render.Page{Cards: []render.Card{{Title: "B", Metrics: []string{"mem"}}}}
	h := startWith(t, func(h *harness) { h.pages = []render.Page{a, b} })
	defer h.stop()
	h.step(0)
	seen := map[string]int{}
	n := h.renders
	for i := 0; i < 40; i++ {
		h.step(time.Second)
		seen[h.last.Page.Cards[0].Title]++
	}
	if seen["A"] == 0 || seen["B"] == 0 {
		t.Fatalf("pages shown: %v", seen)
	}
	if extra := h.renders - n; extra > 6 { // 2 page changes + a minute + data refreshes, not one per second
		t.Fatalf("%d renders in 40 s", extra)
	}
	if len(h.last.Hist["cpu"]) == 0 {
		t.Fatal("sparkline history not sampled")
	}
}

func TestLoop_HistorySampledEveryFiveMinutes(t *testing.T) {
	h := startWith(t, func(h *harness) {
		h.pages = []render.Page{{Cards: []render.Card{{Title: "A", Metrics: []string{"cpu"}, Sparkline: "temp"}, {Title: "B", Metrics: []string{"cpu"}, Sparkline: "temp"}}}}
	})
	defer h.stop()
	h.step(0)
	for i := 0; i < 61; i++ {
		h.step(10 * time.Second)
	}
	if got := h.last.Hist["temp"]; len(got) != 3 || got[0] != 43 {
		t.Fatalf("history %v: want 3 samples in 10 minutes (shared by both cards)", got)
	}
}

func TestLoop_FlippedMountDrawsOnTheOtherSide(t *testing.T) {
	// the clock is top-left in landscape: panel top-right by default, panel bottom-left when flipped
	for flip, wantLower := range map[bool]bool{false: false, true: true} {
		h := startWith(t, func(h *harness) { h.mount = lcd.Mount{Flip: flip} })
		h.step(0)
		h.disp.take()
		h.step(55 * time.Second) // only the clock changes
		rs := h.disp.take()
		if len(rs) == 0 {
			t.Fatal("no update")
		}
		for _, r := range rs {
			if lower := r.Min.Y >= lcd.H/2; lower != wantLower {
				t.Fatalf("flip=%v: clock update at %v", flip, r)
			}
		}
		h.stop()
	}
}

func TestSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 21, 14, 0, 5, 0, zone)
	d := Deps{
		Fetch: func(context.Context) (feed.Result, error) {
			return feed.Result{Doc: feed.Doc{Items: []feed.Item{{Label: "web", State: feed.Down}}}, Ref: now.Unix()}, nil
		},
		Local: func() (local.Metrics, error) { return local.Metrics{CPUPct: 7}, nil },
		Rules: rules, Clock: func() time.Time { return now },
	}
	m := Snapshot(context.Background(), d)
	if m.Kind != scene.Incident || m.Local.CPUPct != 7 || m.Doc == nil || len(m.Page.Cards) == 0 {
		t.Fatalf("%+v", m)
	}
}
