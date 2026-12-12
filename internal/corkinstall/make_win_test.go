package corkinstall

import (
	"archive/zip"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// win32EXE is a PE header asking for subsystem 4.10 (Windows 98).
func win32EXE() []byte {
	b := make([]byte, 0x200)
	copy(b, "MZ")
	binary.LittleEndian.PutUint16(b[0x18:], 0x40)
	binary.LittleEndian.PutUint32(b[0x3C:], 0x80)
	copy(b[0x80:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(b[0x80+24+48:], 4)
	binary.LittleEndian.PutUint16(b[0x80+24+50:], 10)
	return b
}

// makeCork runs `doszer make --cork` in a fresh home; args follow it.
func makeCork(t *testing.T, tmp string, args ...string) (string, error) {
	t.Helper()
	exe := filepath.Join(tmp, "doszer")
	if _, err := os.Stat(exe); err != nil {
		if out, err := exec.Command("go", "build", "-o", exe, "github.com/DemiCloud/doszer/cmd/doszer").CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, out)
		}
	}
	cmd := exec.Command(exe, append([]string{"make", "--cork"}, args...)...)
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+filepath.Join(tmp, "config"), "HOME="+tmp)
	b, err := cmd.CombinedOutput()
	return string(b), err
}

// A Win32 tree needs an OS image: make --cork fails, naming the image and
// --os, when there is none, and builds with one in the system directory or
// given by --os. [meta] start matches the tree with ASCII case folding.
func TestMakeCorkWin32(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the doszer binary")
	}
	game, level := win32EXE(), []byte("level one\n")
	disc := testISO(t, "EXAMPLE", game, level)
	// The tree has Game/game.exe; the manifest says Game/GAME.EXE.
	man := writeManifestTo(t, identityOf(t, disc), "\n[meta]\nstart = \"Game/GAME.EXE\"\n", "Game/game.exe", game, level)

	tmp := t.TempDir()
	empty := filepath.Join(tmp, "empty")
	system := filepath.Join(tmp, "system")
	for _, d := range []string{empty, system} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// An OS image init accepts: whole sectors, at least 7 MB.
	f, err := os.Create(filepath.Join(system, "Windows 98.vhd"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(8 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()

	t.Run("no image", func(t *testing.T) {
		out := filepath.Join(tmp, "none.dosz")
		b, err := makeCork(t, tmp, man, "--from", disc, "--system-dir", empty, "Example Game", out)
		if err == nil {
			t.Fatalf("no image: built an archive\n%s", b)
		}
		for _, want := range []string{"Windows 98", "--os", empty} {
			if !strings.Contains(b, want) {
				t.Errorf("error lacks %q:\n%s", want, b)
			}
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("archive left behind")
		}
	})
	t.Run("image found", func(t *testing.T) {
		out := filepath.Join(tmp, "found.dosz")
		if b, err := makeCork(t, tmp, man, "--from", disc, "--system-dir", system, "Example Game", out); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		zr, err := zip.OpenReader(out)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		found := false
		for _, f := range zr.File {
			if strings.EqualFold(f.Name, "WINDOWS.BAT") {
				found = true
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				rc.Close()
				if !strings.Contains(string(b), "game.exe") {
					t.Errorf("WINDOWS.BAT doesn't start the tree's Game/game.exe:\n%s", b)
				}
			}
		}
		if !found {
			t.Error("no WINDOWS.BAT in the archive")
		}
	})
	t.Run("shell stands in", func(t *testing.T) {
		sys := t.TempDir()
		f, err := os.Create(filepath.Join(sys, "cork.dosz"))
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		w, _ := zw.Create("RUNTIME.TOML")
		w.Write([]byte("name = \"Example Shell\"\nprovides = [\"win98\", \"win95\"]\n"))
		zw.Close()
		f.Close()
		out := filepath.Join(tmp, "shell.dosz")
		if b, err := makeCork(t, tmp, man, "--from", disc, "--system-dir", sys, "Example Game", out); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		zr, err := zip.OpenReader(out)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		var bat string
		for _, f := range zr.File {
			if strings.EqualFold(f.Name, "WINDOWS.BAT") {
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				rc.Close()
				bat = string(b)
			}
		}
		if !strings.Contains(bat, "game.exe") {
			t.Errorf("WINDOWS.BAT doesn't start the game:\n%s", bat)
		}
	})
	t.Run("shell beats image", func(t *testing.T) {
		sys := t.TempDir()
		f, err := os.Create(filepath.Join(sys, "cork.dosz"))
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		w, _ := zw.Create("RUNTIME.TOML")
		w.Write([]byte("name = \"Example Shell\"\nprovides = [\"win98\", \"win95\"]\n"))
		zw.Close()
		f.Close()
		img, err := os.Create(filepath.Join(sys, "Windows 98.vhd"))
		if err != nil {
			t.Fatal(err)
		}
		img.Truncate(8 << 20)
		img.Close()
		out := filepath.Join(tmp, "both.dosz")
		if b, err := makeCork(t, tmp, man, "--from", disc, "--system-dir", sys, "Example Game", out); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		zr, err := zip.OpenReader(out)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		for _, f := range zr.File {
			if strings.EqualFold(f.Name, "DOSZ.TOML") {
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				rc.Close()
				if !strings.Contains(string(b), "cork") || strings.Contains(string(b), "Windows 98") {
					t.Errorf("want the cork shell, not the image:\n%s", b)
				}
			}
		}
	})
	t.Run("--os", func(t *testing.T) {
		out := filepath.Join(tmp, "named.dosz")
		if b, err := makeCork(t, tmp, man, "--from", disc, "--system-dir", empty, "--os", "Windows 98", "Example Game", out); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
	})
}

func TestResolveStart(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"Game/Data/LEVEL1.DAT", "Game/game.exe", "Dup/a", "Dup/A"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, p), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		start, want string
		ok          bool
	}{
		{"Game/game.exe", "Game/game.exe", true},
		{"GAME/GAME.EXE", "Game/game.exe", true},
		{"game/data/level1.dat", "Game/Data/LEVEL1.DAT", true},
		{"/Game/game.exe", "Game/game.exe", true},
		{"Game/missing.exe", "", false},
		{"Game/Data", "", false}, // a folder, not a file
		{"Game/../Game/game.exe", "", false},
		{"Dup/a", "", false}, // two entries fold together
	}
	folds := false // a case-insensitive host folds Dup/a and Dup/A itself
	if es, err := os.ReadDir(filepath.Join(root, "Dup")); err == nil && len(es) == 2 {
		folds = true
	}
	for _, tt := range tests {
		if tt.start == "Dup/a" && !folds {
			continue
		}
		got, err := ResolveStart(root, tt.start)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("ResolveStart(%q) = %q, %v; want %q (ok %v)", tt.start, got, err, tt.want, tt.ok)
		}
	}
}

// A disc with a DOS and a Windows program: the start program says which
// the game runs, so a Win32 start gets Windows (the Cork shell), not DOS.
func TestMakeCorkMixed(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the doszer binary")
	}
	game := win32EXE()
	dos := make([]byte, 0x200)
	copy(dos, "MZ")
	disc := testISO(t, "EXAMPLE", game, dos)
	sum := sum(dos)
	extra := "\n[[file]]\nfrom = \"data/level1.dat\"\nto = \"Game/DOSGAME.EXE\"\nsize = " + strconv.Itoa(len(dos)) + "\nsha256 = \"" + sum + "\"\n" +
		"\n[meta]\nstart = \"Game/game.exe\"\n"
	man := writeManifestTo(t, identityOf(t, disc), extra, "Game/game.exe", game, dos)

	tmp := t.TempDir()
	sys := filepath.Join(tmp, "system")
	if err := os.Mkdir(sys, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(sys, "cork.dosz"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("RUNTIME.TOML")
	w.Write([]byte("name = \"Example Shell\"\nprovides = [\"win98\", \"win95\"]\n"))
	zw.Close()
	f.Close()
	out := filepath.Join(tmp, "mixed.dosz")
	if b, err := makeCork(t, tmp, man, "--from", disc, "--system-dir", sys, "Example Game", out); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	bat := ""
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "WINDOWS.BAT") {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			bat = string(b)
		}
	}
	if !strings.Contains(bat, "game.exe") {
		t.Errorf("a Win32 start under plain DOS: WINDOWS.BAT\n%q", bat)
	}
}
