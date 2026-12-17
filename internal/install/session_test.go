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
	toml := "format = 1\nname = 'Example Game'\n[[install.step]]\nexec = 'D:\\INSTALL.EXE /Q'\n[install]\ninput = '(wait:10)c(enter)'\n"
	for name, data := range map[string]string{manifest.FileName: toml, "DOSZINST.BAT": "stray", "README.TXT": "x"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Prepare(src, m, "")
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
	toml := "format = 1\nname = 'Example Game'\n[boot]\nos = 'Windows 98'\n[[install.step]]\nexec = 'E:\\INSTALL.EXE'\n[install]\n"
	if err := os.WriteFile(filepath.Join(src, manifest.FileName), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Prepare(src, m, "")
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
		if want := "@ECHO OFF\r\nSTART /W COMMAND.COM /C START /W E:\\INSTALL.EXE >NUL\r\n" + forcedShutdown; string(b) != want {
			t.Errorf("WINDOWS.BAT = %q, want %q", b, want)
		}
		return
	}
	t.Error("WINDOWS.BAT missing")
}

// TestPrepareMouseInput: input that uses the mouse is run by the host
// (Session.Script), so the session's DOS.YML must not type it as well.
func TestPrepareMouseInput(t *testing.T) {
	for _, c := range []struct {
		input     string
		wantMouse bool
	}{
		{"(wait:10)c(enter)", false},
		{"(wait:10)(mouse:210,306)(click)", true},
	} {
		src := t.TempDir()
		toml := "format = 1\nname = 'Example Game'\n[[install.step]]\nexec = 'D:\\INSTALL.EXE'\n[install]\ninput = '" + c.input + "'\n"
		if err := os.WriteFile(filepath.Join(src, manifest.FileName), []byte(toml), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := manifest.Load(src)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Prepare(src, m, "")
		if err != nil {
			t.Fatal(err)
		}
		zr, err := zip.OpenReader(s.Content)
		if err != nil {
			s.Close()
			t.Fatal(err)
		}
		yml := ""
		for _, f := range zr.File {
			if f.Name == "DOS.YML" {
				r, _ := f.Open()
				b, _ := io.ReadAll(r)
				r.Close()
				yml = string(b)
			}
		}
		zr.Close()
		if (s.Script != nil) != c.wantMouse {
			t.Errorf("%q: Script set = %v, want %v", c.input, s.Script != nil, c.wantMouse)
		}
		if strings.Contains(yml, "run_input") == c.wantMouse {
			t.Errorf("%q: DOS.YML has run_input = %v, want %v\n%s", c.input, !c.wantMouse, !c.wantMouse, yml)
		}
		s.Close()
	}
}

// TestPrepareWaitFor: wait_for adds a WAITEXE line after the installer's, so
// the session outlasts a stub that starts the real installer and ends.
func TestPrepareWaitFor(t *testing.T) {
	src := t.TempDir()
	toml := "format = 1\nname = 'Example Game'\n[boot]\nos = 'Windows 98'\n[[install.step]]\nexec = 'E:\\SETUP.EXE'\nwait_for = 'REAL.EXE'\n[install]\n"
	if err := os.WriteFile(filepath.Join(src, manifest.FileName), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Prepare(src, m, "")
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
		want := "@ECHO OFF\r\nSTART /W COMMAND.COM /C START /W E:\\SETUP.EXE >NUL\r\nSTART /W D:\\WAITEXE.EXE /W 60 REAL.EXE\r\n" + forcedShutdown
		if string(b) != want {
			t.Errorf("WINDOWS.BAT = %q, want %q", b, want)
		}
		return
	}
	t.Error("WINDOWS.BAT missing")
}

// forcedShutdown ends an OS image session's WINDOWS.BAT (see writeUnattended).
const forcedShutdown = "START /W C:\\WINDOWS\\RUNDLL32.EXE SHELL32.DLL,SHExitWindowsEx 5\r\n"

func TestWaitForProgram(t *testing.T) {
	if got := waitForProgram(0, manifest.InstallStep{Exec: `E:\A.EXE`}, false); got != "" {
		t.Errorf("first step waits: %q", got)
	}
	want := ":W1\r\nIF EXIST E:\\B.EXE GOTO R1\r\nGOTO W1\r\n:R1\r\n"
	if got := waitForProgram(1, manifest.InstallStep{Exec: `E:\B.EXE /Q`}, false); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWaitForProgramReady(t *testing.T) {
	want := ":W1\r\nIF EXIST E:\\HELLFRUI.DLL GOTO R1\r\nGOTO W1\r\n:R1\r\n"
	if got := waitForProgram(1, manifest.InstallStep{Exec: `E:\SETUP.EXE`, Ready: `E:\HELLFRUI.DLL`}, false); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
