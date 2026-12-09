package libretro

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestMachineText(t *testing.T) {
	dir := t.TempDir()
	mk := func(name, yml string) string {
		p := filepath.Join(dir, name)
		f, _ := os.Create(p)
		zw := zip.NewWriter(f)
		if yml != "" {
			w, _ := zw.Create("DOS.YML")
			w.Write([]byte(yml))
		}
		zw.Close()
		f.Close()
		return p
	}
	child := func(name, parent, yml string) string {
		p := filepath.Join(dir, name)
		f, _ := os.Create(p)
		zw := zip.NewWriter(f)
		zw.Create(parent + ".parent")
		if yml != "" {
			w, _ := zw.Create("DOS.YML")
			w.Write([]byte(yml))
		}
		zw.Close()
		f.Close()
		return p
	}
	mk("rt.dosz", "cpu_type: generic_pentium\nmem_size: 65536\n")
	tests := []struct {
		name    string
		content string
		opts    map[string]string
		want    string
	}{
		{"parent defaults", child("c.dosz", "rt.dosz", ""), nil, "Pentium · 64 MB"},
		{"child over parent", child("d.dosz", "rt.dosz", "mem_size: 32768\n"), nil, "Pentium · 32 MB"},
		{"defaults", "x.iso", nil, "Auto · 16 MB"},
		{"options", "x.iso", map[string]string{"dosbox_pure_cpu_type": "pentium_mmx", "dosbox_pure_memory_size": "64"}, "Pentium MMX · 64 MB"},
		{"no extended", "x.iso", map[string]string{"dosbox_pure_memory_size": "none"}, "Auto · 0 MB"},
		{"dos.yml wins", mk("a.dosz", "cpu_type: generic_pentium\r\nmem_size: 65536\r\n"), map[string]string{"dosbox_pure_memory_size": "8"}, "Pentium · 64 MB"},
		{"no dos.yml", mk("b.dosz", ""), map[string]string{"dosbox_pure_memory_size": "8"}, "Auto · 8 MB"},
	}
	for _, tc := range tests {
		if got := machineText(tc.content, tc.opts); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRAMMatches(t *testing.T) {
	for _, c := range []struct {
		cfg  string
		mb   int
		want bool
	}{
		{"16 MB", 16, true},
		{"32 MB", 16, false},
		{"0 MB", 16, true},
		{"0 MB", 1, false},
		{"0 MB", 64, false},
	} {
		if got := ramMatches(c.cfg, c.mb); got != c.want {
			t.Errorf("ramMatches(%q, %d) = %v", c.cfg, c.mb, got)
		}
	}
}

func TestActualMachine(t *testing.T) {
	for _, c := range []struct {
		in, cpu string
		mb      int
	}{
		{"cpu=45 pages=4096 cycles=3000 auto", "486", 16},
		{"cpu=55 pages=16384 cycles=-1", "Pentium MMX", 64},
		{"cpu=ff pages=256 cycles=1", "486DX (mixed)", 1},
	} {
		cpu, mb, ok := actualMachine(c.in)
		if !ok || cpu != c.cpu || mb != c.mb {
			t.Errorf("%q = %q %d %v", c.in, cpu, mb, ok)
		}
	}
}
