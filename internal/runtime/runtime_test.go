package runtime

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/platform"
)

var (
	win16  = platform.Target{Platform: platform.Win16, Major: 3, Minor: 10}
	win95  = platform.Target{Platform: platform.Win32, Major: 4, Minor: 0}
	win98  = platform.Target{Platform: platform.Win32, Major: 4, Minor: 10}
	winme  = platform.Target{Platform: platform.Win32, Major: 4, Minor: 90}
	dosExe = platform.Target{Platform: platform.DOS}
)

func TestParse(t *testing.T) {
	tests := []struct {
		name, in, err string
	}{
		{"ok", "name = \"X\"\nprovides = [\"win98\", \"custom-tag\"]\nlicense = \"MIT\"\nfuture = 1\n", ""},
		{"version", "name = \"X\"\nprovides = [\"win98\"]\nversion = \"4.10.2222\"\nredistributable = true\n", ""},
		{"version not a string", "name = \"X\"\nprovides = [\"win98\"]\nversion = 1\n", "runtime manifest"},
		{"no name", "provides = [\"win98\"]\n", "name is required"},
		{"no provides", "name = \"X\"\n", "at least one tag"},
		{"bad tag", "name = \"X\"\nprovides = [\"Win98\"]\n", "not a tag"},
		{"duplicate", "name = \"X\"\nprovides = [\"win98\", \"win98\"]\n", "twice"},
		{"all errors", "provides = [\"A\"]\n", "name is required"},
		{"not toml", "name = ", "runtime manifest"},
		{"machine", "name = \"X\"\nprovides = [\"win98\"]\n[machine]\nmem_size = 65536\n", ""},
		{"machine bad", "name = \"X\"\nprovides = [\"win98\"]\n[machine]\nmem_size = 1000\n", "machine.mem_size"},
	}
	for _, tc := range tests {
		_, err := Parse([]byte(tc.in))
		switch {
		case tc.err == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.err)
		}
	}
	if _, err := Parse([]byte("provides = [\"A\"]\n")); err == nil || !strings.Contains(err.Error(), "not a tag") {
		t.Errorf("errors are not joined: %v", err)
	}
}

func TestMeets(t *testing.T) {
	tests := []struct {
		provides []string
		need     platform.Target
		want     bool
	}{
		{[]string{"win98"}, win95, true}, // win98 implies win95
		{[]string{"win98"}, win98, true},
		{[]string{"win98"}, winme, false},
		{[]string{"winme"}, win98, true},
		{[]string{"win95"}, win98, false},
		{[]string{"win98"}, win16, false}, // no other implication
		{[]string{"win98", "win31"}, win16, true},
		{[]string{"win31"}, win95, false},
		{[]string{"custom"}, win95, false},
		{[]string{"custom"}, dosExe, true},
		{[]string{"win31"}, platform.Target{Platform: platform.NotProgram}, true},
	}
	for _, tc := range tests {
		if got := (&Runtime{Provides: tc.provides}).Meets(tc.need); got != tc.want {
			t.Errorf("%v meets %v = %v", tc.provides, tc.need, got)
		}
	}
}

func TestHighest(t *testing.T) {
	if got := (&Runtime{Provides: []string{"win31", "win98", "win95"}}).Highest(); got != win98 {
		t.Errorf("got %v", got)
	}
	if got := (&Runtime{Provides: []string{"custom"}}).Highest(); got.Platform != platform.NotProgram {
		t.Errorf("custom: got %v", got)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	manifest := "name = \"Example Shell\"\nprovides = [\"win98\"]\n"
	shell := filepath.Join(dir, "shell.dosz")
	f, _ := os.Create(shell)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("runtime.toml") // any case
	w.Write([]byte(manifest))
	zw.Close()
	f.Close()
	plain := filepath.Join(dir, "plain.dosz")
	f, _ = os.Create(plain)
	zw = zip.NewWriter(f)
	zw.Create("WIN.COM")
	zw.Close()
	f.Close()
	img := filepath.Join(dir, "Windows 98.vhd")
	os.WriteFile(filepath.Join(dir, "WINDOWS 98.Runtime.TOML"), []byte(manifest), 0o644)

	if r, err := Read(shell, true); err != nil || r == nil || r.Name != "Example Shell" {
		t.Errorf("shell: %v %v", r, err)
	}
	if r, err := Read(plain, true); err != nil || r != nil {
		t.Errorf("shell without one: %v %v", r, err)
	}
	if r, err := Read(img, false); err != nil || r == nil || r.Highest() != win98 {
		t.Errorf("image: %v %v", r, err)
	}
	if r, err := Read(filepath.Join(dir, "Other.vhd"), false); err != nil || r != nil {
		t.Errorf("image without one: %v %v", r, err)
	}
}

func TestParseVersion(t *testing.T) {
	r, err := Parse([]byte("name = \"X\"\nprovides = [\"dos\"]\nversion = \"0.3.1\"\nredistributable = true\n"))
	if err != nil || r.Version != "0.3.1" || !r.Redistributable {
		t.Fatalf("got %+v, %v", r, err)
	}
	if r, _ = Parse([]byte("name = \"X\"\nprovides = [\"dos\"]\n")); r.Version != "" || r.Redistributable {
		t.Errorf("defaults: %+v", r)
	}
}
