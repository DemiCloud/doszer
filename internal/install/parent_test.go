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

func fixtureZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func childManifest(t *testing.T) (string, *manifest.Manifest) {
	t.Helper()
	src := t.TempDir()
	toml := "format = 1\nname = 'Example Expansion'\n[boot]\nos = 'Windows 98'\nparent = 'Example.dosz'\n[[install.step]]\nexec = 'E:\\SETUP.EXE'\n[install]\n"
	if err := os.WriteFile(filepath.Join(src, manifest.FileName), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	return src, m
}

func TestFindParent(t *testing.T) {
	_, m := childManifest(t)
	roms := t.TempDir()
	fixtureZip(t, filepath.Join(roms, "sub", "example.DOSZ"), map[string]string{"GAME/GAME.EXE": "x"})
	other := filepath.Join(t.TempDir(), "elsewhere.dosz")
	fixtureZip(t, other, map[string]string{"GAME/GAME.EXE": "x"})
	noParent := *m
	noParent.Boot.Parent = ""
	broken := t.TempDir()
	fixtureZip(t, filepath.Join(broken, "Example.dosz"), map[string]string{"Missing.dosz.parent": ""})

	tests := []struct {
		name    string
		m       *manifest.Manifest
		flag    string
		dirs    []string
		want    string
		wantErr string
	}{
		{"found in a folder, any case", m, "", []string{roms}, filepath.Join(roms, "sub", "example.DOSZ"), ""},
		{"flag wins", m, other, []string{roms}, other, ""},
		{"missing", m, "", []string{t.TempDir()}, "", "not found in the ROM folders"},
		{"no parent in the manifest", &noParent, "", []string{roms}, "", ""},
		{"flag without a parent", &noParent, other, nil, "", "no boot.parent"},
		{"parent's own parent missing", m, "", []string{broken}, "", "Missing.dosz not found"},
	}
	for _, tt := range tests {
		got, err := FindParent(tt.m, tt.flag, tt.dirs)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%s: err = %v, want %q", tt.name, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%s: = %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}
}

// TestPrepareParent: the session content names the parent with a marker, the
// parent chain sits beside it, and WINDOWS.BAT imports the chain's registry
// files before the first step.
func TestPrepareParent(t *testing.T) {
	src, m := childManifest(t)
	roms := t.TempDir()
	parent := filepath.Join(roms, "Base.dosz")
	fixtureZip(t, parent, map[string]string{
		"Grand.dosz.parent": "",
		"GAME/INSTALL.REG":  "REGEDIT4\r\n",
		"GAME/GAME.EXE":     "x",
	})
	fixtureZip(t, filepath.Join(roms, "Grand.dosz"), map[string]string{"Program Files/Lib/install.reg": "REGEDIT4\r\n"})

	s, err := Prepare(src, m, parent)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, n := range []string{"Example.dosz", "Grand.dosz"} {
		if _, err := os.Stat(filepath.Join(s.Dir, n)); err != nil {
			t.Errorf("%s not staged: %v", n, err)
		}
	}
	zr, err := zip.OpenReader(s.Content)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	got := map[string]string{}
	for _, f := range zr.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		got[f.Name] = string(b)
	}
	if v, ok := got["Example.dosz.parent"]; !ok || v != "" {
		t.Errorf("parent marker = %q, %v", v, ok)
	}
	want := `START /W C:\WINDOWS\REGEDIT.EXE /S "D:\GAME\INSTALL.REG"` + "\r\n" +
		`START /W C:\WINDOWS\REGEDIT.EXE /S "D:\Program Files\Lib\install.reg"` + "\r\n" + "START /W COMMAND.COM /C START /W E:\\SETUP.EXE"
	if !strings.Contains(got["WINDOWS.BAT"], want) {
		t.Errorf("WINDOWS.BAT = %q, want it to contain %q", got["WINDOWS.BAT"], want)
	}
}
