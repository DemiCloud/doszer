package repack_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/repack"
)

func writeTestShell(t *testing.T, path, name, version string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	files["RUNTIME.TOML"] = "name = \"" + name + "\"\nprovides = [\"dos\"]\nversion = \"" + version + "\"\nredistributable = true\n"
	for n, c := range files {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestRepackUnembedKeepsChangedFiles: only the files RUNTIME.TOML lists, as
// listed, go; a changed file and an unlisted one stay.
func TestRepackUnembedKeepsChangedFiles(t *testing.T) {
	sys := t.TempDir()
	writeTestShell(t, filepath.Join(sys, "one.dosz"), "Shell One", "1.0", map[string]string{"ONE/RT.EXE": "one", "ONE/CFG.INI": "cfg", "AUTOEXEC.BAT": "rem\r\n"})
	in := buildArchive(t, "format = 1\nname = \"Shell Game\"\n\n[boot]\nshell = \"one\"\n", map[string]string{"GAME/G.TXT": "mine", "ONE/GAME.INI": "not listed"})
	dir := t.TempDir()
	static := filepath.Join(dir, "static.dosz")
	if _, err := repack.Run(repack.Options{InputPath: in, OutputPath: static, Embed: &build.Embed{SystemDir: sys}}); err != nil {
		t.Fatal(err)
	}
	if rt := readZipFile(t, readZip(t, static)["RUNTIME.TOML"]); !strings.Contains(rt, `path = "ONE/CFG.INI"`) || strings.Contains(rt, "GAME.INI") {
		t.Errorf("RUNTIME.TOML = %q", rt)
	}
	edited := filepath.Join(dir, "cfg.ini")
	if err := os.WriteFile(edited, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	mid := filepath.Join(dir, "mid.dosz")
	if _, err := repack.Run(repack.Options{InputPath: static, OutputPath: mid, Add: map[string]string{"ONE/CFG.INI": edited}}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.dosz")
	if _, err := repack.Run(repack.Options{InputPath: mid, OutputPath: out, Unembed: true, SystemDir: sys}); err != nil {
		t.Fatal(err)
	}
	got := readZip(t, out)
	if got["ONE/RT.EXE"] != nil || got["RUNTIME.TOML"] != nil {
		t.Errorf("left %v", keys(got))
	}
	for _, n := range []string{"ONE/CFG.INI", "ONE/GAME.INI", "GAME/G.TXT"} {
		if got[n] == nil {
			t.Errorf("%s was removed", n)
		}
	}
}

// TestRepackUnembedAndSwap:--unembed removes the runtime's files and
// names its shell again; --shell with --embed swaps in another one.
func TestRepackUnembedAndSwap(t *testing.T) {
	sys := t.TempDir()
	writeTestShell(t, filepath.Join(sys, "one.dosz"), "Shell One", "1.0", map[string]string{"ONE/RT.EXE": "one", "AUTOEXEC.BAT": "rem one\n"})
	writeTestShell(t, filepath.Join(sys, "two.dosz"), "Shell Two", "2.0", map[string]string{"TWO/RT.EXE": "two", "AUTOEXEC.BAT": "rem two\n"})

	in := buildArchive(t, "format = 1\nname = \"Shell Game\"\n\n[boot]\nshell = \"one\"\n", map[string]string{"GAME/G.TXT": "mine"})
	dir := t.TempDir()
	static := filepath.Join(dir, "static.dosz")
	if _, err := repack.Run(repack.Options{InputPath: in, OutputPath: static, Embed: &build.Embed{SystemDir: sys}}); err != nil {
		t.Fatalf("embed: %v", err)
	}
	// A settling repack, as a user's would be.
	settled := filepath.Join(dir, "settled.dosz")
	if _, err := repack.Run(repack.Options{InputPath: static, OutputPath: settled}); err != nil {
		t.Fatalf("settle: %v", err)
	}

	out := filepath.Join(dir, "unembedded.dosz")
	if _, err := repack.Run(repack.Options{InputPath: settled, OutputPath: out, Unembed: true, SystemDir: sys}); err != nil {
		t.Fatalf("unembed: %v", err)
	}
	got := readZip(t, out)
	for _, n := range []string{"RUNTIME.TOML", "ONE/RT.EXE", "AUTOEXEC.BAT"} {
		if got[n] != nil {
			t.Errorf("%s still in the archive", n)
		}
	}
	if got["GAME/G.TXT"] == nil {
		t.Error("the archive's own file is gone")
	}
	if m := readZipFile(t, got["DOSZ.TOML"]); !strings.Contains(m, "shell") || !strings.Contains(m, "one") || strings.Contains(m, "exec") {
		t.Errorf("manifest does not name the shell alone:\n%s", m)
	}

	swapped := filepath.Join(dir, "swapped.dosz")
	if _, err := repack.Run(repack.Options{InputPath: settled, OutputPath: swapped, Shell: "two", Embed: &build.Embed{SystemDir: sys}, SystemDir: sys}); err != nil {
		t.Fatalf("swap: %v", err)
	}
	got = readZip(t, swapped)
	if got["ONE/RT.EXE"] != nil || got["TWO/RT.EXE"] == nil {
		t.Errorf("swap left %v", keys(got))
	}
	if rt := readZipFile(t, got["RUNTIME.TOML"]); !strings.Contains(rt, "Shell Two") {
		t.Errorf("RUNTIME.TOML = %q", rt)
	}
	if c := readZipFile(t, got["AUTOEXEC.BAT"]); !strings.Contains(c, "two") {
		t.Errorf("AUTOEXEC.BAT = %q, want the new shell's", c)
	}

	// Upgrade: the archive's runtime version is gone from the system
	// directory; the named shell's paths are replaced, changed files too.
	os.Remove(filepath.Join(sys, "one.dosz"))
	writeTestShell(t, filepath.Join(sys, "one.dosz"), "Shell One", "1.1", map[string]string{"ONE/RT.EXE": "one new", "AUTOEXEC.BAT": "rem one new\n"})
	up := filepath.Join(dir, "up.dosz")
	if _, err := repack.Run(repack.Options{InputPath: settled, OutputPath: up, Shell: "one", Embed: &build.Embed{SystemDir: sys}, SystemDir: sys}); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	got = readZip(t, up)
	if rt := readZipFile(t, got["RUNTIME.TOML"]); !strings.Contains(rt, "1.1") {
		t.Errorf("RUNTIME.TOML = %q, want version 1.1", rt)
	}
	if c := readZipFile(t, got["ONE/RT.EXE"]); c != "one new" {
		t.Errorf("ONE/RT.EXE = %q, want the new one", c)
	}

	if _, err := repack.Run(repack.Options{InputPath: in, OutputPath: filepath.Join(dir, "x.dosz"), Unembed: true, SystemDir: sys}); err == nil {
		t.Error("unembedding an archive with no runtime succeeded")
	}
}
