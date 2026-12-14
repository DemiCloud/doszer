package install

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/manifest"
)

// TestPrepareUnattendedPlain: under the plain model the installer on a disc
// (D:) is run by a batch file on C:, which AUTOBOOT.DBP names, because
// AUTOBOOT.DBP's own program must exist when it is read (before D: is
// mounted); the batch ends the guest with EXIT.
func TestPrepareUnattendedPlain(t *testing.T) {
	src := t.TempDir()
	toml := "format = 1\nname = 'Example Game'\n[install]\nexec = 'D:\\INSTALL.EXE /Q'\ninput = '(wait:10)c(enter)'\n"
	for name, data := range map[string]string{manifest.FileName: toml, "DOSZINST.BAT": "stray", "README.TXT": "x"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Prepare(src, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	zr, err := zip.OpenReader(s.Content)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	got := map[string]string{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		got[f.Name] = string(b)
	}
	if got["DOSZINST.BAT"] != "@ECHO OFF\r\nD:\\INSTALL.EXE /Q\r\nEXIT\r\n" {
		t.Errorf("DOSZINST.BAT = %q", got["DOSZINST.BAT"])
	}
	if !strings.HasPrefix(got["AUTOBOOT.DBP"], `C:\DOSZINST.BAT`) {
		t.Errorf("AUTOBOOT.DBP = %q", got["AUTOBOOT.DBP"])
	}
	if !strings.Contains(got["DOS.YML"], "run_input: (wait:10)c(enter)") {
		t.Errorf("DOS.YML = %q", got["DOS.YML"])
	}
	if _, ok := got["README.TXT"]; !ok {
		t.Error("README.TXT missing")
	}
}

// TestPrepareUnattendedOS: under the OS image model WINDOWS.BAT starts the
// installer with START /W, or the guest would shut down under it.
func TestPrepareUnattendedOS(t *testing.T) {
	src := t.TempDir()
	toml := "format = 1\nname = 'Example Game'\n[boot]\nos = 'Windows 98'\n[install]\nexec = 'E:\\INSTALL.EXE'\n"
	if err := os.WriteFile(filepath.Join(src, manifest.FileName), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Prepare(src, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	zr, err := zip.OpenReader(s.Content)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "WINDOWS.BAT" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		if want := "@ECHO OFF\r\nSTART /W E:\\INSTALL.EXE >NUL\r\n"; string(b) != want {
			t.Errorf("WINDOWS.BAT = %q, want %q", b, want)
		}
		return
	}
	t.Error("WINDOWS.BAT missing")
}
