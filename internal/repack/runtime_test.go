package repack_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/repack"
)

// A repack finds the shell's runtime in the system directory and applies
// its [machine] to a manifest that sets none (§13.3); one that does keeps
// its own value.
func TestRepackAppliesRuntimeMachine(t *testing.T) {
	sys := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sys, "sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(sys, "sh", "Shell.dosz"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("RUNTIME.TOML")
	w.Write([]byte("name = \"Example Shell\"\nprovides = [\"win98\"]\n[machine]\nmem_size = 262144\ncpu_type = \"generic_pentium\"\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	for _, tc := range []struct {
		name, extra, want string
	}{
		{"unset", "", "mem_size: 262144"},
		{"own value kept", "[machine]\nmem_size = 32768\n", "mem_size: 32768"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := buildArchive(t, "format = 1\nname = \"Test Game\"\n[boot]\nshell = 'sh/Shell'\n"+tc.extra, nil)
			out := filepath.Join(t.TempDir(), "out.dosz")
			if _, err := repack.Run(repack.Options{InputPath: in, OutputPath: out, SystemDir: sys}); err != nil {
				t.Fatalf("Run: %v", err)
			}
			files := readZip(t, out)
			got := readZipFile(t, files["DOS.YML"])
			if !strings.Contains(got, tc.want) || !strings.Contains(got, "cpu_type: generic_pentium") {
				t.Errorf("DOS.YML lacks %q and the runtime's cpu_type:\n%s", tc.want, got)
			}
			if tc.extra == "" && strings.Contains(readZipFile(t, files["DOSZ.TOML"]), "[machine]") {
				t.Errorf("runtime defaults written into DOSZ.TOML")
			}
		})
	}
}
