package corkinstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestScan(t *testing.T) {
	setup := []byte("MZ setup")
	level := []byte("level one data")
	iso := testISO(t, "GAME", setup, level)

	t.Run("unknown without loose", func(t *testing.T) {
		_, _, err := Scan(iso, false)
		if !errors.Is(err, ErrUnknownInstaller) {
			t.Fatalf("err = %v, want ErrUnknownInstaller", err)
		}
	})

	t.Run("loose replay", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "out")
		keep := filepath.Join(dir, "draft.toml")
		rep, _, err := RunScan(Options{Discs: []string{iso}, Out: out}, true, keep)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Files == 0 {
			t.Fatal("no files written")
		}
		got, err := os.ReadFile(filepath.Join(out, "game", "DATA", "LEVEL1.DAT"))
		if err != nil || string(got) != string(level) {
			t.Fatalf("LEVEL1.DAT = %q, %v", got, err)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("draft not kept: %v", err)
		}
		// The kept draft replays on its own.
		out2 := filepath.Join(dir, "out2")
		rep2, err := Run(Options{Manifest: keep, Discs: []string{iso}, Out: out2})
		if err != nil {
			t.Fatal(err)
		}
		if rep2.Hash != rep.Hash {
			t.Fatalf("hash %s != %s", rep2.Hash, rep.Hash)
		}
	})

	t.Run("no disc", func(t *testing.T) {
		if _, _, err := RunScan(Options{Out: filepath.Join(t.TempDir(), "o")}, false, ""); err == nil {
			t.Fatal("want error")
		}
	})
}
