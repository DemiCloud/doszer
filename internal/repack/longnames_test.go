package repack_test

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/repack"
)

// longNamesShell writes a shell archive whose runtime manifest is
// manifestExtra on top of a plain one.
func longNamesShell(t *testing.T, path, extra string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for n, c := range map[string]string{
		"RUNTIME.TOML":  "name = \"Example Shell\"\nprovides = [\"win98\"]\nversion = \"1\"\nredistributable = true\n" + extra,
		"WINDOWS.BAT":   "rem\r\n",
		"CORK/LOAD.EXE": "loader",
	} {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// A runtime that declares longnames gets short names and a map; one that
// does not is left alone, whatever its file is called. Repacking the
// result gives the same bytes.
func TestLongNamesFollowTheRuntimeManifest(t *testing.T) {
	game := map[string]string{
		"Saved Games/Slot 1.sav": "save",
		"Game Data/readme.txt":   "text",
		"GAME.EXE":               "exe",
	}
	tests := []struct {
		name, shellFile, extra string
		renamed                bool
	}{
		{"declared, any file name", "loader.dosz", "longnames = \"cork-1\"\n", true},
		{"cork.dosz without the key", "cork.dosz", "", false},
		{"unknown value", "loader.dosz", "longnames = \"other\"\n", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sys := t.TempDir()
			longNamesShell(t, filepath.Join(sys, tc.shellFile), tc.extra)
			src := t.TempDir()
			shell := strings.TrimSuffix(tc.shellFile, ".dosz")
			writeFile(t, src, "DOSZ.TOML", "format = 1\nname = \"Example Game\"\n[boot]\nshell = \""+shell+"\"\n")
			for n, c := range game {
				writeFile(t, src, n, c)
			}
			out := filepath.Join(t.TempDir(), "out.dosz")
			res, err := build.Run(build.Options{SourceDir: src, OutputPath: out, Embed: &build.Embed{SystemDir: sys}})
			if err != nil {
				t.Fatal(err)
			}
			z := readZip(t, out)
			_, hasMap := z["CORK/NAMES.MAP"]
			if hasMap != tc.renamed || (res.LongNames > 0) != tc.renamed {
				t.Fatalf("map = %v, renamed = %d, want renamed %v: %v", hasMap, res.LongNames, tc.renamed, keys(z))
			}
			if !tc.renamed {
				if z["Saved Games/Slot 1.sav"] == nil {
					t.Errorf("a long name changed: %v", keys(z))
				}
				return
			}
			if z["Saved Games/Slot 1.sav"] != nil || z["GAME.EXE"] == nil || z["CORK/LOAD.EXE"] == nil || z["WINDOWS.BAT"] == nil {
				t.Errorf("entries: %v", keys(z))
			}
			m := readZipFile(t, z["CORK/NAMES.MAP"])
			if !strings.HasPrefix(m, "CORK-NAMES 1\r\n") || !strings.Contains(m, "\tSaved Games\\Slot 1.sav\r\n") || !strings.Contains(m, "\tGame Data\r\n") {
				t.Errorf("NAMES.MAP = %q", m)
			}
			if rt := readZipFile(t, z["RUNTIME.TOML"]); strings.Contains(rt, "NAMES.MAP") {
				t.Errorf("the map is not the runtime's file:\n%s", rt)
			}

			again := filepath.Join(t.TempDir(), "again.dosz")
			if _, err := repack.Run(repack.Options{InputPath: out, OutputPath: again, SystemDir: sys}); err != nil {
				t.Fatal(err)
			}
			a, _ := os.ReadFile(out)
			b, _ := os.ReadFile(again)
			if !bytes.Equal(a, b) {
				t.Errorf("repack changed the archive: %v", keys(readZip(t, again)))
			}
		})
	}
}
