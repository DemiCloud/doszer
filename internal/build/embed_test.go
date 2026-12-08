package build_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/build"
)

const shellRuntime = "name = \"Example Shell\"\nprovides = [\"dos\"]\nversion = \"1.2\"\nredistributable = true\n"

// writeShell writes a shell archive with the given files.
func writeShell(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "shell.dosz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	zw.Close()
	f.Close()
	return p
}

func TestEmbedShell(t *testing.T) {
	base := func() map[string]string {
		return map[string]string{
			"RUNTIME.TOML":   shellRuntime,
			"DOSZ.TOML":      "format = 1\n",
			"DOSZ.ICO":       "shell icon",
			"EXAMPLE/RT.EXE": "loader",
		}
	}
	with := func(k, v string) map[string]string { m := base(); m[k] = v; return m }
	priv := strings.Replace(shellRuntime, "redistributable = true", "redistributable = false", 1)

	tests := []struct {
		name    string
		shell   map[string]string
		allow   bool
		start   string // game's own start file, "" for none
		wantErr string
		wantExe string // boot.exec in the embedded manifest
	}{
		{"windows.bat", base(), false, "WINDOWS.BAT", "", `C:\WINDOWS.BAT`},
		{"shell's own start file", with("AUTOEXEC.BAT", "rem"), false, "", "", `C:\AUTOEXEC.BAT`},
		{"windows.bat wins", with("AUTOEXEC.BAT", "rem"), false, "WINDOWS.BAT", "", `C:\WINDOWS.BAT`},
		{"no start file", base(), false, "", "no WINDOWS.BAT", ""},
		{"not redistributable", with("RUNTIME.TOML", priv), false, "WINDOWS.BAT", "not marked redistributable", ""},
		{"private allowed", with("RUNTIME.TOML", priv), true, "WINDOWS.BAT", "", `C:\WINDOWS.BAT`},
		{"autoboot in shell", with("AUTOBOOT.DBP", "x"), false, "WINDOWS.BAT", "AUTOBOOT.DBP", ""},
		{"no runtime manifest", map[string]string{"DOSZ.TOML": "format = 1\n"}, false, "WINDOWS.BAT", "no RUNTIME.TOML", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := t.TempDir()
			writeFile(t, src, "DOSZ.TOML", "format = 1\nname = \"Example Game\"\n[boot]\nshell = \"example/shell\"\n")
			writeFile(t, src, "GAME.EXE", "game")
			writeFile(t, src, "EXAMPLE/RT.EXE", "the game's own")
			if tc.start != "" {
				writeFile(t, src, tc.start, "game start")
			}
			out := filepath.Join(t.TempDir(), "out.dosz")
			res, err := build.Run(build.Options{
				SourceDir: src, OutputPath: out,
				Embed:      &build.Embed{Shell: writeShell(t, tc.shell), AllowPrivate: tc.allow},
				Provenance: &build.Provenance{Generator: "test"},
			})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if _, e := os.Stat(out); e == nil {
					t.Error("output left behind")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.Embedded == nil || res.Embedded.Version != "1.2" {
				t.Errorf("Embedded = %+v", res.Embedded)
			}
			z := readZip(t, out)
			if got := readZipFile(t, z["RUNTIME.TOML"]); !strings.HasPrefix(got, shellRuntime) && !tc.allow {
				t.Errorf("RUNTIME.TOML = %q", got)
			}
			if got := readZipFile(t, z["EXAMPLE/RT.EXE"]); got != "the game's own" {
				t.Errorf("game file did not win: %q", got)
			}
			if _, ok := z["DOSZ.ICO"]; ok {
				t.Error("the shell's icon was added")
			}
			if got := readZipFile(t, z["AUTOBOOT.DBP"]); got != tc.wantExe {
				t.Errorf("AUTOBOOT.DBP = %q, want %q", got, tc.wantExe)
			}
			if m := readZipFile(t, z["DOSZ.TOML"]); strings.Contains(m, "shell") || !strings.Contains(m, "exec") {
				t.Errorf("embedded manifest still names the shell:\n%s", m)
			}
			zr, _ := zip.OpenReader(out)
			defer zr.Close()
			if got := strings.Contains(zr.Comment, "not redistributable"); got != tc.allow {
				t.Errorf("comment %q: private note = %v, want %v", zr.Comment, got, tc.allow)
			}
		})
	}
}
