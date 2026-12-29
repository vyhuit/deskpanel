package lcd

import (
	"bytes"
	"errors"
	"image"
	"testing"
	"time"
)

type fakePort struct {
	buf      bytes.Buffer
	writes   int
	failAt   int // fail on this write number (1-based); 0 = never
	closed   bool
	maxChunk int
}

func (f *fakePort) Write(p []byte) (int, error) {
	f.writes++
	if f.failAt != 0 && f.writes == f.failAt {
		return 0, errors.New("EIO")
	}
	if len(p) > f.maxChunk {
		f.maxChunk = len(p)
	}
	f.buf.Write(p)
	return len(p), nil
}
func (f *fakePort) Close() error { f.closed = true; return nil }

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time      { return c.t }
func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }

func newTestDisplay(ports []*fakePort, openErr *int) (*Display, *fakeClock, *int) {
	opened := 0
	clk := &fakeClock{t: time.Unix(1000, 0)}
	d := NewDisplay(func() (Port, error) {
		if openErr != nil && *openErr > 0 {
			*openErr--
			return nil, errors.New("ENOENT")
		}
		p := ports[opened]
		opened++
		return p, nil
	})
	d.now = clk.now
	return d, clk, &opened
}

func TestDisplay_BlitBytes(t *testing.T) {
	p := &fakePort{}
	d, _, _ := newTestDisplay([]*fakePort{p}, nil)
	if err := d.Init(); err != nil {
		t.Fatal(err)
	}
	orient := EncodeOrientationPortrait()
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	r := image.Rect(0, 0, W, 20)
	if err := d.Blit(img, r); err != nil {
		t.Fatal(err)
	}
	b := p.buf.Bytes()
	if !bytes.Equal(b[:16], orient[:]) {
		t.Fatalf("first packet not orientation: %v", b[:16])
	}
	hdr := EncodeCmd(DisplayBitmap, 0, 0, W-1, 19)
	if !bytes.Equal(b[16:22], hdr[:]) {
		t.Fatalf("bitmap header %v want %v", b[16:22], hdr)
	}
	if got, want := len(b)-22, 2*W*20; got != want {
		t.Fatalf("data bytes %d want %d", got, want)
	}
	if p.maxChunk > W*8 {
		t.Fatalf("chunk %d > %d", p.maxChunk, W*8)
	}
	if d.Reconnected() {
		t.Fatal("first open must not count as reconnect")
	}
}

func TestDisplay_ReopenAfterWriteError(t *testing.T) {
	p1 := &fakePort{failAt: 3} // orientation=1, header=2, first data chunk=3 fails
	p2 := &fakePort{}          // receives only RESET
	p3 := &fakePort{}
	d, clk, opened := newTestDisplay([]*fakePort{p1, p2, p3}, nil)
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	if err := d.Blit(img, image.Rect(0, 0, W, H)); err == nil {
		t.Fatal("expected error mid-frame")
	}
	if !p1.closed {
		t.Fatal("port not closed after error")
	}
	// within backoff: no reopen attempt
	if err := d.Blit(img, image.Rect(0, 0, 8, 8)); err == nil || *opened != 1 {
		t.Fatalf("should wait for backoff, opened=%d err=%v", *opened, err)
	}
	clk.add(1100 * time.Millisecond)
	_ = d.Blit(img, image.Rect(0, 0, 8, 8)) // sends RESET on p2, waits for the panel
	clk.add(5 * time.Second)
	if err := d.Blit(img, image.Rect(0, 0, 8, 8)); err != nil {
		t.Fatal(err)
	}
	if *opened != 3 {
		t.Fatalf("opened=%d", *opened)
	}
	orient := EncodeOrientationPortrait()
	if !bytes.Equal(p3.buf.Bytes()[:16], orient[:]) {
		t.Fatal("orientation not resent after reopen")
	}
	if !d.Reconnected() || d.Reconnected() {
		t.Fatal("Reconnected must be true exactly once")
	}
}

func TestDisplay_OpenFailsBackoff(t *testing.T) {
	fails := 3
	p := &fakePort{}
	d, clk, _ := newTestDisplay([]*fakePort{p}, &fails)
	if err := d.Init(); err == nil {
		t.Fatal("want error")
	}
	if err := d.Init(); !errors.Is(err, ErrBackoff) {
		t.Fatalf("want ErrBackoff, got %v", err)
	}
	clk.add(1 * time.Second) // backoff 1s
	_ = d.Init()             // fail #2 -> backoff 2s
	clk.add(1 * time.Second)
	if err := d.Init(); !errors.Is(err, ErrBackoff) {
		t.Fatalf("backoff must have doubled, got %v", err)
	}
	clk.add(1 * time.Second)
	_ = d.Init() // fail #3 -> 4s
	clk.add(4 * time.Second)
	if err := d.Init(); err != nil {
		t.Fatalf("should open now: %v", err)
	}
	for i := 0; i < 20; i++ { // backoff caps at 30s
		d.backoff = nextBackoff(d.backoff)
	}
	if d.backoff != 30*time.Second {
		t.Fatalf("cap = %v", d.backoff)
	}
}

func TestDisplay_BrightnessAndPower(t *testing.T) {
	p := &fakePort{}
	d, _, _ := newTestDisplay([]*fakePort{p}, nil)
	if err := d.Brightness(40); err != nil {
		t.Fatal(err)
	}
	if err := d.Power(false); err != nil {
		t.Fatal(err)
	}
	b := p.buf.Bytes()[16:]
	br := EncodeBrightness(40)
	off := EncodeCmd(ScreenOff, 0, 0, 0, 0)
	if !bytes.Equal(b, append(br[:], off[:]...)) {
		t.Fatalf("got %v", b)
	}
}

func TestDisplay_WriteErrorResetsPanelBeforeReuse(t *testing.T) {
	// a write timeout mid-bitmap leaves the firmware waiting for pixel bytes: the next session
	// must start with RESET (panel reboots ~5 s), never with orientation/commands that would be eaten as pixels
	p1 := &fakePort{failAt: 3}
	p2 := &fakePort{}
	p3 := &fakePort{}
	d, clk, opened := newTestDisplay([]*fakePort{p1, p2, p3}, nil)
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	if err := d.Blit(img, image.Rect(0, 0, W, H)); err == nil {
		t.Fatal("expected error")
	}
	clk.add(1100 * time.Millisecond)
	if err := d.Init(); !errors.Is(err, ErrBackoff) {
		t.Fatalf("after resetting, must wait for the panel: %v", err)
	}
	rst := EncodeCmd(Reset, 0, 0, 0, 0)
	if !bytes.Equal(p2.buf.Bytes(), rst[:]) || !p2.closed {
		t.Fatalf("p2 got %v closed=%v, want only RESET then close", p2.buf.Bytes(), p2.closed)
	}
	clk.add(5 * time.Second)
	if err := d.Init(); err != nil {
		t.Fatal(err)
	}
	o := EncodeOrientationPortrait()
	if *opened != 3 || !bytes.Equal(p3.buf.Bytes(), o[:]) || !d.Reconnected() {
		t.Fatalf("opened=%d p3=%v", *opened, p3.buf.Bytes())
	}
}
