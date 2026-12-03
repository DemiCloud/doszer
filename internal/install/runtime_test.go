package install

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/DemiCloud/doszer/internal/platform"
)

// writeShell writes a .dosz shell in dir holding a runtime manifest (none
// when manifest is empty).
func writeShell(t *testing.T, dir, name, manifest string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name+".dosz"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("WIN.COM")
	w.Write([]byte("x"))
	if manifest != "" {
		w, _ = zw.Create("RUNTIME.TOML")
		w.Write([]byte(manifest))
	}
	zw.Close()
	f.Close()
}

func TestRuntimeDeclared(t *testing.T) {
	dir := t.TempDir()
	// A shell named like Windows 3.1 that provides Windows 98.
	writeShell(t, dir, "dospe", "name = \"Example Shell\"\nprovides = [\"win98\", \"win95\"]\n")
	writeShell(t, dir, "plain", "")
	writeShell(t, dir, "Win98 shell", "name = \"X\"\nprovides = [\"win31\"]\n") // declared beats its name
	writeShell(t, dir, "broken", "provides = []")                               // invalid: ignored, guessed

	win95 := platform.Target{Platform: platform.Win32, Major: 4}
	win98 := platform.Target{Platform: platform.Win32, Major: 4, Minor: 10}
	win16 := platform.Target{Platform: platform.Win16, Major: 3, Minor: 10}
	tests := []struct {
		name string
		need platform.Target
		runs bool
		sys  string
	}{
		{"dospe", win95, true, SystemWin9x},
		{"dospe", win98, true, SystemWin9x},
		{"plain", win95, false, SystemWin3x}, // guessed: a shell is Windows 3.x
		{"plain", win16, true, SystemWin3x},
		{"Win98 shell", win95, false, SystemWin3x},
		{"broken", win95, false, SystemWin3x},
	}
	files := map[string]SystemFile{}
	for _, f := range SystemFiles(dir) {
		files[f.Name] = f
	}
	for _, tc := range tests {
		if got := files[tc.name].Runs(tc.need); got != tc.runs {
			t.Errorf("%s runs %v = %v", tc.name, tc.need, got)
		}
		if got := SystemOfIn(dir, tc.name, ""); got != tc.sys {
			t.Errorf("SystemOfIn(%s) = %s, want %s", tc.name, got, tc.sys)
		}
	}
	if got := SystemOf("dospe", ""); got != SystemWin3x { // no system dir: the name is all there is
		t.Errorf("SystemOf without a directory = %s", got)
	}
	if got := files["dospe"].Provided(); got != win98 {
		t.Errorf("Provided = %v", got)
	}
}
