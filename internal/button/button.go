// Package button turns short presses of the case power button into events: during the Night scene
// one press shows the normal screen, the next press puts it back to sleep. Optional (power_button).
//
// logind owns the button's system meaning (deploy/10-power-key.conf): short press = ignore,
// long press = poweroff. We only read /dev/input (group `input`) and count presses released within
// MaxHold, so holding the button to power off never also toggles the screen.
package button

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	evSize   = 24 // struct input_event on 64-bit Linux: timeval (16) + type (2) + code (2) + value (4)
	evSyn    = 0
	evKey    = 1
	keyPower = 116
	// MaxHold: a press held longer than this is a "hold" (logind powers off on a long press), not a toggle.
	MaxHold = 1500 * time.Millisecond
)

// Find returns the event devices named "Power Button" under root (root "/" in production).
func Find(root string) []string {
	names, _ := filepath.Glob(filepath.Join(root, "sys/class/input/event*/device/name"))
	sort.Strings(names)
	var devs []string
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil || strings.TrimSpace(string(b)) != "Power Button" {
			continue
		}
		ev := filepath.Base(filepath.Dir(filepath.Dir(n))) // .../eventN/device/name → eventN
		devs = append(devs, filepath.Join(root, "dev/input", ev))
	}
	return devs
}

// readPresses sends one value on out per short press read from r, until r fails or ends.
// Durations come from the kernel's event timestamps, so the loop needs no clock.
func readPresses(r io.Reader, out chan<- struct{}) error {
	buf := make([]byte, evSize)
	var down time.Duration
	pressed := false
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			return err
		}
		typ := binary.LittleEndian.Uint16(buf[16:])
		code := binary.LittleEndian.Uint16(buf[18:])
		if typ != evKey || code != keyPower {
			continue
		}
		at := time.Duration(binary.LittleEndian.Uint64(buf[0:]))*time.Second +
			time.Duration(binary.LittleEndian.Uint64(buf[8:]))*time.Microsecond
		switch int32(binary.LittleEndian.Uint32(buf[20:])) {
		case 1: // press
			down, pressed = at, true
		case 0: // release
			if pressed && at-down <= MaxHold {
				select {
				case out <- struct{}{}:
				default: // the loop has one pending already; extra presses in the same second are noise
				}
			}
			pressed = false
		}
		// 2 = autorepeat: ignored
	}
}

// Watch reads every power-button device until ctx ends. Without a readable device (no `input`
// group in the unit, unusual hardware) it logs why and returns a channel that never fires:
// the screen keeps working, only the button does nothing.
func Watch(ctx context.Context, root string, logf func(string, ...any)) <-chan struct{} {
	out := make(chan struct{}, 1)
	devs := Find(root)
	if len(devs) == 0 {
		logf("button: no power button device found; button disabled")
		return out
	}
	opened := 0
	for _, dev := range devs {
		f, err := os.Open(dev)
		if err != nil {
			logf("button: %v (unit needs SupplementaryGroups=input + DeviceAllow=char-input r)", err)
			continue
		}
		opened++
		go func() { <-ctx.Done(); f.Close() }()
		go func(dev string) {
			if err := readPresses(f, out); err != nil && ctx.Err() == nil {
				logf("button: %s: %v", dev, err)
			}
		}(dev)
	}
	if opened > 0 {
		logf("button: watching %d power button device(s)", opened)
	}
	return out
}
