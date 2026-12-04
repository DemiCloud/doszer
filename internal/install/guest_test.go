package install

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestGuestName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"OUT.TXT", "guest/OUT.TXT"},
		{"SIERRA/ANTARA/SAVE/COMBAT.QCK", "guest/SIERRA/ANTARA/SAVE/COMBAT.QCK"},
		{"../../etc/passwd", "guest/etc/passwd"},
		{"..", ""},
		{"/abs/x", "guest/abs/x"},
		{"a\\b\\c.txt", "guest/a/b/c.txt"},
		{"we:ird*na?me", "guest/we_ird_na_me"},
		{"", ""},
	} {
		if got := guestName(c.in); got != c.want {
			t.Errorf("guestName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestZipEntries(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.zip")
	f, _ := os.Create(p)
	w := zip.NewWriter(f)
	x, _ := w.Create("OUT.TXT")
	x.Write([]byte("dump"))
	w.Close()
	f.Close()
	if m := zipEntries(p); len(m) != 1 || m["OUT.TXT"][1] != 4 {
		t.Errorf("zipEntries = %v", m)
	}
	if m := zipEntries(filepath.Join(dir, "none.zip")); m != nil {
		t.Errorf("missing zip: %v", m)
	}
}
