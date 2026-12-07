package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DemiCloud/doszer/internal/manifest"
	dosruntime "github.com/DemiCloud/doszer/internal/runtime"
)

func TestApplyRuntimeMachine(t *testing.T) {
	rt := &dosruntime.Runtime{Machine: manifest.Machine{"mem_size": int64(65536), "cpu_type": "pentium"}}
	tests := []struct {
		name string
		have manifest.Machine
		rt   *dosruntime.Runtime
		want manifest.Machine
	}{
		{"no runtime", manifest.Machine{"mem_size": int64(8192)}, nil, manifest.Machine{"mem_size": int64(8192)}},
		{"fills", nil, rt, manifest.Machine{"mem_size": int64(65536), "cpu_type": "pentium"}},
		{"game wins", manifest.Machine{"mem_size": int64(8192)}, rt, manifest.Machine{"mem_size": int64(8192), "cpu_type": "pentium"}},
	}
	for _, tc := range tests {
		m := &manifest.Manifest{Machine: tc.have}
		applyRuntimeMachine(m, tc.rt)
		if len(m.Machine) != len(tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, m.Machine, tc.want)
			continue
		}
		for k, v := range tc.want {
			if m.Machine[k] != v {
				t.Errorf("%s: %s = %v, want %v", tc.name, k, m.Machine[k], v)
			}
		}
	}
	if len(rt.Machine) != 2 || rt.Machine["mem_size"] != int64(65536) {
		t.Errorf("runtime changed: %v", rt.Machine)
	}
}

func TestFindRuntimeImage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Win98.img"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	side := "name = \"X\"\nprovides = [\"win98\"]\n[machine]\nmem_size = 65536\n"
	if err := os.WriteFile(filepath.Join(dir, "Win98.runtime.toml"), []byte(side), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &manifest.Manifest{Boot: manifest.Boot{OS: "Win98"}}
	if rt := findRuntime(dir, m); rt == nil || rt.Machine["mem_size"] != int64(65536) {
		t.Errorf("found %+v", rt)
	}
	if findRuntime("", m) != nil || findRuntime(dir, &manifest.Manifest{Boot: manifest.Boot{OS: "../x"}}) != nil {
		t.Error("found a runtime it should not")
	}
}
