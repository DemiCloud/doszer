package install

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestCaptured(t *testing.T) {
	changes := []Change{
		{Path: "GAME/A.EXE", Kind: Added},
		{Path: "GAME/INSTALL.LOG", Kind: Added},
		{Path: "GAME/OLD.DAT", Kind: Deleted},
		{Path: "TMP/X.TMP", Kind: Added},
		{Path: "GAME/SUB/B.CFG", Kind: Modified},
	}
	tests := []struct {
		name string
		dir  string
		trim []string
		want string
	}{
		{"all under dir", "GAME", nil, "GAME/A.EXE GAME/INSTALL.LOG GAME/SUB/B.CFG"},
		{"trim a log", "GAME", []string{"**/*.log"}, "GAME/A.EXE GAME/SUB/B.CFG"},
		{"root", "", []string{"tmp/**"}, "GAME/A.EXE GAME/INSTALL.LOG GAME/SUB/B.CFG"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, c := range Captured(changes, tt.dir, tt.trim) {
				got = append(got, c.Path)
			}
			if s := strings.Join(got, " "); s != tt.want {
				t.Errorf("got %q, want %q", s, tt.want)
			}
		})
	}
}

// The hash ignores dates and the order changes come in, and follows content
// and path (compared in upper case).
func TestCaptureHash(t *testing.T) {
	now := time.Now()
	fsys := fstest.MapFS{
		"GAME/A.EXE": {Data: []byte("a")},
		"GAME/B.CFG": {Data: []byte("b")},
	}
	sum := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	line := func(p, c string) string { return p + " " + sum(c) + "\n" }
	want := sum(line("GAME/A.EXE", "a") + line("GAME/B.CFG", "b"))

	tests := []struct {
		name    string
		fsys    fstest.MapFS
		changes []Change
		same    bool
	}{
		{"reference", fsys, []Change{{Path: "GAME/A.EXE"}, {Path: "GAME/B.CFG"}}, true},
		{"order and dates", fsys, []Change{{Path: "GAME/B.CFG", Modified: now}, {Path: "GAME/A.EXE", Modified: now.Add(time.Hour)}}, true},
		{"other content", fstest.MapFS{"GAME/A.EXE": {Data: []byte("x")}, "GAME/B.CFG": {Data: []byte("b")}}, []Change{{Path: "GAME/A.EXE"}, {Path: "GAME/B.CFG"}}, false},
		{"fewer files", fsys, []Change{{Path: "GAME/A.EXE"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CaptureHash(tt.fsys, tt.changes)
			if err != nil {
				t.Fatal(err)
			}
			if (got == want) != tt.same {
				t.Errorf("hash %s, reference %s, same = %v", got, want, tt.same)
			}
		})
	}
	if _, err := CaptureHash(fsys, []Change{{Path: "GAME/NONE"}}); err == nil {
		t.Error("a missing file did not fail")
	}
}

func TestWithoutDerived(t *testing.T) {
	changes := []Change{
		{Path: "WINDOWS/SYSTEM/MSVCP50.DLL", Kind: Added},
		{Path: "Games/Zipper/OTHER.DLL", Kind: Added},
	}
	want := []FileSum{
		{"GAMES/INSTALL.REG", "a"},
		{"GAMES/ZIPPER/RECOIL/MSVCP50.DLL", "b"},
		{"GAMES/ZIPPER/RECOIL/OTHER.DLL", "c"},
		{"GAMES/ZIPPER/RECOIL/GAME.EXE", "d"},
	}
	got := WithoutDerived(want, changes)
	if len(got) != 2 || got[0].Path != "GAMES/ZIPPER/RECOIL/OTHER.DLL" || got[1].Path != "GAMES/ZIPPER/RECOIL/GAME.EXE" {
		t.Errorf("WithoutDerived = %v", got)
	}
}
