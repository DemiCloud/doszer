package library

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"Vinyl Goddess from Mars":       "Vinyl Goddess from Mars",
		"Witchaven II: Blood Vengeance": "Witchaven II - Blood Vengeance",
		`What? <Now>/"Then"|*`:          "What Now Then",
		" . Dotted .":                   "Dotted",
	} {
		if got := FileName(in); got != want {
			t.Errorf("FileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenameArchive(t *testing.T) {
	dir, saves := t.TempDir(), t.TempDir()
	old := filepath.Join(dir, "Goddess.dosz")
	writeArchive(t, old, map[string]string{"GAME.EXE": "MZ"})
	for _, f := range []string{"Goddess.pure.zip", "Goddess-CDRIVE.sav", "Goddess-A2E786FC.sav", "Other.pure.zip"} {
		os.WriteFile(filepath.Join(saves, f), []byte(f), 0o644)
	}
	stats, _ := LoadStats(filepath.Join(t.TempDir(), "playtime.json"), []string{dir})
	stats.Add(old, time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), time.Minute)

	if d := DSaves(old, saves); !reflect.DeepEqual(d, []string{"Goddess-A2E786FC.sav"}) {
		t.Errorf("DSaves = %v", d)
	}
	renamed, moved, err := RenameArchive(old, "Vinyl Goddess: From Mars", saves, stats)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "Vinyl Goddess - From Mars.dosz"); renamed != want {
		t.Errorf("renamed %s, want %s", renamed, want)
	}
	if want := []string{"Vinyl Goddess - From Mars.pure.zip", "Vinyl Goddess - From Mars-CDRIVE.sav"}; !reflect.DeepEqual(moved, want) {
		t.Errorf("moved %v", moved)
	}
	if _, err := os.Stat(filepath.Join(saves, "Goddess-A2E786FC.sav")); err != nil {
		t.Error("the D: save was moved or removed")
	}
	if stats.Get(renamed).Seconds != 60 || stats.Get(old).Seconds != 0 {
		t.Errorf("stats not moved: %+v", stats.Games)
	}

	// A parent others use keeps its name.
	parent := filepath.Join(dir, "Base.dosp")
	writeArchive(t, parent, map[string]string{"X.TXT": "x"})
	writeArchive(t, filepath.Join(dir, "Child.dosz"), map[string]string{"Base.dosp.parent": ""})
	if _, _, err := RenameArchive(parent, "New Base", saves, nil); err == nil {
		t.Error("renamed a parent in use")
	}
}

func TestRenameArchiveRelabelsSaveFolder(t *testing.T) {
	dir, base := t.TempDir(), t.TempDir()
	old := filepath.Join(dir, "Goddess.dosz")
	writeArchive(t, old, map[string]string{"GAME.EXE": "MZ"})
	folder := filepath.Join(base, "Goddess [0123456789ab]")
	os.Mkdir(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "Goddess.pure.zip"), []byte("x"), 0o644)

	if _, _, err := RenameArchive(old, "Vinyl", folder, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "Vinyl [0123456789ab]", "Vinyl.pure.zip")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("old folder name remains")
	}
}
