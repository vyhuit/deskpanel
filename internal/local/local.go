// Package local reads this machine's own metrics straight from /proc and /sys (no exec, no allocation-heavy parsing).
package local

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Metrics is a snapshot of the local machine.
type Metrics struct {
	CPUPct     float64
	MemUsedMB  int
	MemTotalMB int
	TempC      float64        // CPU package temperature (coretemp); 0 when the machine has no such sensor
	DiskPct    int            // usage of the root filesystem
	Disks      map[string]int // usage of the extra mount points in Reader.DiskPaths
	Load1      float64        // 1-minute load average
	NProc      int            // logical CPUs (to judge the load)
	UptimeS    int64          // seconds since boot
}

// Reader keeps the previous CPU counters to compute usage as a delta.
type Reader struct {
	Root            string   // "" means "/"
	DiskPaths       []string // extra mount points to measure (absolute paths, not relative to Root)
	prevBusy, prevT uint64
	nproc           int
	hwmon           string // cached coretemp temp1_input path
}

func (r *Reader) path(p string) string {
	if r.Root == "" {
		return "/" + p
	}
	return filepath.Join(r.Root, p)
}

// Read returns current metrics. CPUPct is 0 on the first call.
func (r *Reader) Read() (Metrics, error) {
	var m Metrics
	if err := r.mem(&m); err != nil {
		return m, err
	}
	if err := r.cpu(&m); err != nil {
		return m, err
	}
	m.TempC = r.temp()
	root := r.Root
	if root == "" {
		root = "/"
	}
	m.DiskPct, _ = diskPct(root)
	for _, p := range r.DiskPaths {
		if v, ok := diskPct(p); ok {
			if m.Disks == nil {
				m.Disks = map[string]int{}
			}
			m.Disks[p] = v
		}
	}
	r.load(&m)
	return m, nil
}

// diskPct is the used share of the filesystem holding path, on the same basis as df.
func diskPct(path string) (int, bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0, false
	}
	used := uint64(st.Blocks) - uint64(st.Bfree)
	avail := used + uint64(st.Bavail)
	if avail == 0 {
		return 0, false
	}
	return int((used*100 + avail - 1) / avail), true
}

// load fills the load average, CPU count and uptime; a missing file leaves zeros.
func (r *Reader) load(m *Metrics) {
	if b, err := os.ReadFile(r.path("proc/loadavg")); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			m.Load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if b, err := os.ReadFile(r.path("proc/uptime")); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			up, _ := strconv.ParseFloat(f[0], 64)
			m.UptimeS = int64(up)
		}
	}
	m.NProc = r.nproc
}

func (r *Reader) mem(m *Metrics) error {
	b, err := os.ReadFile(r.path("proc/meminfo"))
	if err != nil {
		return err
	}
	var total, avail int
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.Atoi(f[1])
		switch f[0] {
		case "MemTotal:":
			total = v
		case "MemAvailable:":
			avail = v
		}
	}
	m.MemTotalMB, m.MemUsedMB = total/1024, (total-avail)/1024
	return nil
}

func (r *Reader) cpu(m *Metrics) error {
	b, err := os.ReadFile(r.path("proc/stat"))
	if err != nil {
		return err
	}
	line, rest, _ := bytes.Cut(b, []byte("\n"))
	r.nproc = 0
	for len(rest) > 3 && string(rest[:3]) == "cpu" { // cpu0, cpu1, … follow the total line
		r.nproc++
		_, rest, _ = bytes.Cut(rest, []byte("\n"))
	}
	f := strings.Fields(string(line))
	if len(f) < 5 || f[0] != "cpu" {
		return nil
	}
	var total, idle uint64
	for i, s := range f[1:] {
		v, _ := strconv.ParseUint(s, 10, 64)
		total += v
		if i == 3 || i == 4 { // idle, iowait
			idle += v
		}
	}
	busy := total - idle
	if r.prevT != 0 && total > r.prevT {
		m.CPUPct = float64(busy-r.prevBusy) * 100 / float64(total-r.prevT)
	}
	r.prevBusy, r.prevT = busy, total
	return nil
}

func (r *Reader) temp() float64 {
	if r.hwmon == "" {
		dirs, _ := filepath.Glob(r.path("sys/class/hwmon/hwmon*"))
		for _, d := range dirs {
			if n, err := os.ReadFile(filepath.Join(d, "name")); err == nil && strings.TrimSpace(string(n)) == "coretemp" {
				r.hwmon = filepath.Join(d, "temp1_input")
				break
			}
		}
	}
	if r.hwmon == "" {
		return 0
	}
	b, err := os.ReadFile(r.hwmon)
	if err != nil {
		r.hwmon = "" // hwmon index may change after reboot; rescan next time
		return 0
	}
	v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return float64(v) / 1000
}
