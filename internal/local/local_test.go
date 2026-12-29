package local

import (
	"os"
	"path/filepath"
	"testing"
)

func copyRoot(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.Walk("testdata/root", func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata/root", p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestRead_Mem(t *testing.T) {
	r := &Reader{Root: copyRoot(t)}
	m, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if m.MemTotalMB != 14336 || m.MemUsedMB != 1024 {
		t.Fatalf("mem = %d/%d", m.MemUsedMB, m.MemTotalMB)
	}
}

func TestRead_TempCoretemp(t *testing.T) {
	r := &Reader{Root: copyRoot(t)}
	m, _ := r.Read()
	if m.TempC != 43.0 {
		t.Fatalf("temp = %v, want 43 (coretemp, not acpitz)", m.TempC)
	}
}

func TestRead_CPUDelta(t *testing.T) {
	root := copyRoot(t)
	r := &Reader{Root: root}
	m, _ := r.Read()
	if m.CPUPct != 0 {
		t.Fatalf("first read must be 0, got %v", m.CPUPct)
	}
	// +50 busy (user+system), +150 idle -> 25%
	os.WriteFile(filepath.Join(root, "proc/stat"), []byte("cpu  130 0 120 950 0 0 0 0 0 0\n"), 0o644)
	m, _ = r.Read()
	if m.CPUPct != 25 {
		t.Fatalf("cpu = %v want 25", m.CPUPct)
	}
}

func TestRead_MissingHwmon(t *testing.T) {
	root := copyRoot(t)
	os.RemoveAll(filepath.Join(root, "sys"))
	m, err := (&Reader{Root: root}).Read()
	if err != nil || m.TempC != 0 {
		t.Fatalf("err=%v temp=%v", err, m.TempC)
	}
}

func TestRead_DiskPct(t *testing.T) {
	m, err := (&Reader{Root: copyRoot(t)}).Read()
	if err != nil || m.DiskPct < 0 || m.DiskPct > 100 {
		t.Fatalf("disk=%d err=%v", m.DiskPct, err)
	}
}

func TestRead_LoadUptimeNProc(t *testing.T) {
	m, err := (&Reader{Root: copyRoot(t)}).Read()
	if err != nil || m.Load1 != 0.42 || m.UptimeS != 273840 || m.NProc != 1 {
		t.Fatalf("load=%v uptime=%d nproc=%d err=%v", m.Load1, m.UptimeS, m.NProc, err)
	}
}

func TestRead_MissingLoadFilesAreZero(t *testing.T) {
	root := copyRoot(t)
	os.Remove(filepath.Join(root, "proc/loadavg"))
	os.Remove(filepath.Join(root, "proc/uptime"))
	m, err := (&Reader{Root: root}).Read()
	if err != nil || m.Load1 != 0 || m.UptimeS != 0 {
		t.Fatalf("load=%v uptime=%d err=%v", m.Load1, m.UptimeS, err)
	}
}

func TestRead_ExtraDisk(t *testing.T) {
	dir := t.TempDir()
	m, err := (&Reader{Root: copyRoot(t), DiskPaths: []string{dir, "/definitely/not/there"}}).Read()
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := m.Disks[dir]; !ok || v < 0 || v > 100 {
		t.Fatalf("disks=%v", m.Disks)
	}
	if _, ok := m.Disks["/definitely/not/there"]; ok {
		t.Fatal("a missing mount point must be absent, not 0%")
	}
}
