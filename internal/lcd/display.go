package lcd

import (
	"errors"
	"fmt"
	"image"
	"time"
)

// Port is the byte sink to the panel (serial port in production).
type Port interface {
	Write(p []byte) (int, error)
	Close() error
}

// Opener opens a fresh Port; called again after every failure.
type Opener func() (Port, error)

// ErrBackoff means the port is closed and the next open attempt is not due yet.
var ErrBackoff = errors.New("lcd: waiting before reopening port")

// Display writes to the panel and transparently reopens the port after errors.
// It never sleeps: callers retry on their own tick, the Display only rate-limits opens.
type Display struct {
	open        Opener
	port        Port
	now         func() time.Time
	backoff     time.Duration
	nextTry     time.Time
	everOpened  bool
	reconnected bool
	needReset   bool // a write failed mid-stream: firmware state unknown, RESET before reuse
}

// NewDisplay returns a Display that opens lazily.
func NewDisplay(open Opener) *Display { return &Display{open: open, now: time.Now} }

func nextBackoff(b time.Duration) time.Duration {
	if b < time.Second {
		return time.Second
	}
	return min(b*2, 30*time.Second)
}

func (d *Display) ensure() error {
	if d.port != nil {
		return nil
	}
	if d.now().Before(d.nextTry) {
		return ErrBackoff
	}
	p, err := d.open()
	if err != nil {
		d.backoff = nextBackoff(d.backoff)
		d.nextTry = d.now().Add(d.backoff)
		return fmt.Errorf("lcd open: %w", err)
	}
	if d.needReset {
		// The panel may still be waiting for the rest of a bitmap; anything we send now would be
		// swallowed as pixels and desync the stream. Reboot it and reopen after ~5 s.
		rst := EncodeCmd(Reset, 0, 0, 0, 0)
		_, werr := p.Write(rst[:])
		_ = p.Close()
		if werr != nil {
			d.backoff = nextBackoff(d.backoff)
			d.nextTry = d.now().Add(d.backoff)
			return fmt.Errorf("lcd reset: %w", werr)
		}
		d.needReset = false
		d.nextTry = d.now().Add(5 * time.Second)
		return ErrBackoff
	}
	d.port = p
	o := EncodeOrientationPortrait()
	if _, err := p.Write(o[:]); err != nil {
		d.fail()
		return fmt.Errorf("lcd orientation: %w", err)
	}
	d.backoff = 0
	if d.everOpened {
		d.reconnected = true
	}
	d.everOpened = true
	return nil
}

func (d *Display) fail() {
	d.needReset = true
	if d.port != nil {
		_ = d.port.Close()
		d.port = nil
	}
	d.backoff = nextBackoff(d.backoff)
	d.nextTry = d.now().Add(d.backoff)
}

func (d *Display) write(b []byte) error {
	if err := d.ensure(); err != nil {
		return err
	}
	if _, err := d.port.Write(b); err != nil {
		d.fail()
		return fmt.Errorf("lcd write: %w", err)
	}
	return nil
}

// Init opens the port (if needed) and sets orientation.
func (d *Display) Init() error { return d.ensure() }

// Blit sends panel-coordinate rect r of img (a W×H panel buffer).
func (d *Display) Blit(img *image.RGBA, r image.Rectangle) error {
	r = r.Intersect(image.Rect(0, 0, W, H))
	if r.Empty() {
		return nil
	}
	h := EncodeCmd(DisplayBitmap, r.Min.X, r.Min.Y, r.Max.X-1, r.Max.Y-1)
	if err := d.write(h[:]); err != nil {
		return err
	}
	data := EncodeRGB565LE(img, r)
	for len(data) > 0 {
		n := min(W*8, len(data))
		if err := d.write(data[:n]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// Brightness sets backlight 0..100 %.
func (d *Display) Brightness(pct int) error {
	b := EncodeBrightness(pct)
	return d.write(b[:])
}

// Power turns the panel on or off.
func (d *Display) Power(on bool) error {
	c := ScreenOff
	if on {
		c = ScreenOn
	}
	b := EncodeCmd(c, 0, 0, 0, 0)
	return d.write(b[:])
}

// Reset asks the panel to reboot; the port is closed and reopened on the next write.
func (d *Display) Reset() error {
	b := EncodeCmd(Reset, 0, 0, 0, 0)
	err := d.write(b[:])
	if d.port != nil {
		_ = d.port.Close()
		d.port = nil
	}
	d.nextTry = d.now().Add(5 * time.Second) // the panel needs ~5 s to come back
	return err
}

// Reconnected reports (once) that the port was reopened since the last call,
// meaning the panel content is unknown and must be fully redrawn.
func (d *Display) Reconnected() bool {
	r := d.reconnected
	d.reconnected = false
	return r
}
