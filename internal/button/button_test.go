package button

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ev encodes one struct input_event (amd64: timeval 16 B + type u16 + code u16 + value s32).
func ev(at time.Duration, typ, code uint16, val int32) []byte {
	b := make([]byte, evSize)
	binary.LittleEndian.PutUint64(b[0:], uint64(at/time.Second))
	binary.LittleEndian.PutUint64(b[8:], uint64((at%time.Second)/time.Microsecond))
	binary.LittleEndian.PutUint16(b[16:], typ)
	binary.LittleEndian.PutUint16(b[18:], code)
	binary.LittleEndian.PutUint32(b[20:], uint32(val))
	return b
}

func count(t *testing.T, events ...[]byte) int {
	t.Helper()
	out := make(chan struct{}, 10)
	_ = readPresses(bytes.NewReader(bytes.Join(events, nil)), out)
	return len(out)
}

func TestShortPressCounts(t *testing.T) {
	n := count(t,
		ev(100*time.Second, evKey, keyPower, 1),
		ev(100*time.Second, evSyn, 0, 0),
		ev(100*time.Second+200*time.Millisecond, evKey, keyPower, 0))
	if n != 1 {
		t.Fatalf("short press: got %d events, want 1", n)
	}
}

func TestLongHoldIsIgnored(t *testing.T) {
	// holding to power off must not also toggle the screen
	if n := count(t, ev(100*time.Second, evKey, keyPower, 1), ev(103*time.Second, evKey, keyPower, 0)); n != 0 {
		t.Fatalf("long hold: got %d events, want 0", n)
	}
}

func TestOtherKeysAndAutorepeatIgnored(t *testing.T) {
	n := count(t,
		ev(1*time.Second, evKey, 142 /* KEY_SLEEP */, 1), ev(1*time.Second, evKey, 142, 0),
		ev(2*time.Second, evKey, keyPower, 1), ev(2*time.Second+10*time.Millisecond, evKey, keyPower, 2), // repeat
		ev(2*time.Second+300*time.Millisecond, evKey, keyPower, 0),
		ev(3*time.Second, evKey, keyPower, 0)) // stray release without press
	if n != 1 {
		t.Fatalf("got %d events, want 1", n)
	}
}

func TestTwoPresses(t *testing.T) {
	n := count(t,
		ev(1*time.Second, evKey, keyPower, 1), ev(1*time.Second+100*time.Millisecond, evKey, keyPower, 0),
		ev(5*time.Second, evKey, keyPower, 1), ev(5*time.Second+100*time.Millisecond, evKey, keyPower, 0))
	if n != 2 {
		t.Fatalf("got %d, want 2", n)
	}
}

func TestFindPowerButtons(t *testing.T) {
	root := t.TempDir()
	mk := func(ev, name string) {
		d := filepath.Join(root, "sys/class/input", ev, "device")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "name"), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("event0", "Sleep Button")
	mk("event1", "Power Button")
	mk("event2", "Power Button")
	mk("event5", "AT Translated Set 2 keyboard")
	got := Find(root)
	want := []string{filepath.Join(root, "dev/input/event1"), filepath.Join(root, "dev/input/event2")}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("Find = %v, want %v", got, want)
	}
}

func TestWatchWithoutDevicesNeverFiresAndLogsOnce(t *testing.T) {
	logs := 0
	ch := Watch(context.Background(), t.TempDir(), func(string, ...any) { logs++ })
	select {
	case <-ch:
		t.Fatal("fired without a device")
	case <-time.After(50 * time.Millisecond):
	}
	if logs != 1 {
		t.Fatalf("logs = %d, want 1 (say once that the button is off, never crash)", logs)
	}
}

func TestWatchUnreadableDeviceDoesNotCrash(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "sys/class/input/event1/device")
	_ = os.MkdirAll(d, 0o755)
	_ = os.WriteFile(filepath.Join(d, "name"), []byte("Power Button\n"), 0o644)
	// dev/input/event1 does not exist → open fails (like a missing `input` group in the unit)
	logs := 0
	ch := Watch(context.Background(), root, func(string, ...any) { logs++ })
	select {
	case <-ch:
		t.Fatal("fired without a readable device")
	case <-time.After(50 * time.Millisecond):
	}
	if logs == 0 {
		t.Fatal("expected a log line explaining why the button is off")
	}
}
