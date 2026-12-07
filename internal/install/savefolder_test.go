package install

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestZip(t *testing.T, p string, files map[string]string) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveFolder(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	base := t.TempDir()
	a := filepath.Join(t.TempDir(), "Example Game.dosz")
	writeTestZip(t, a, map[string]string{"GAME.EXE": "MZ", "DOSZ.TOML": "a"})
	first, err := SaveFolder(a, base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(first), "Example Game [") {
		t.Fatalf("folder %s", first)
	}

	// A manifest edit keeps the folder.
	writeTestZip(t, a, map[string]string{"GAME.EXE": "MZ", "DOSZ.TOML": "b"})
	if got, _ := SaveFolder(a, base); got != first {
		t.Errorf("manifest edit: %s, want %s", got, first)
	}

	// A folder with another name but the same hash is still found.
	renamed := filepath.Join(base, "Other"+first[strings.LastIndex(first, " ["):])
	os.Mkdir(renamed, 0o755)
	if got, _ := SaveFolder(a, base); got != renamed {
		t.Errorf("by hash: %s, want %s", got, renamed)
	}

	// A file change starts a new folder.
	writeTestZip(t, a, map[string]string{"GAME.EXE": "MZ2"})
	if got, _ := SaveFolder(a, base); got == renamed || got == first {
		t.Errorf("file change kept %s", got)
	}
}
