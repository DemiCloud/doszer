package install

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
	"time"
)

func writeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "g.dosz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(data))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

// An archive's files under the install folder, minus trimmed ones, hash as
// the same files installed do; the manifest and files outside don't count.
func TestArchiveSumsMatchInstall(t *testing.T) {
	p := writeZip(t, map[string]string{
		"DOSZ.TOML":        "x",
		"Game/a.exe":       "a",
		"Game/b.cfg":       "b",
		"Game/install.log": "log",
		"DISC/DISC.ISO":    "iso",
	})
	got, err := ArchiveSums(p, "GAME", []string{"**/*.log"})
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"GAME/A.EXE": {Data: []byte("a")}, "GAME/B.CFG": {Data: []byte("b")}}
	want, err := CaptureHash(fsys, []Change{{Path: "GAME/A.EXE", Modified: time.Now()}, {Path: "GAME/B.CFG"}})
	if err != nil {
		t.Fatal(err)
	}
	if h := HashSums(got); h != want {
		t.Errorf("archive hash %s, install hash %s", h, want)
	}
}

func TestDiffSums(t *testing.T) {
	want := []FileSum{{"A", "1"}, {"B", "2"}, {"C", "3"}}
	got := []FileSum{{"A", "1"}, {"B", "x"}, {"D", "4"}}
	d := DiffSums(want, got)
	exp := []string{"+ D (installed, not expected)", "- C (expected, not installed)", "~ B (content differs)"}
	if len(d) != 3 || !reflect.DeepEqual(map[string]bool{d[0]: true, d[1]: true, d[2]: true}, map[string]bool{exp[0]: true, exp[1]: true, exp[2]: true}) {
		t.Errorf("diff = %q", d)
	}
	if len(DiffSums(want, want)) != 0 {
		t.Error("same files differ")
	}
}
