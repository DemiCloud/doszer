package platform

import (
	"encoding/binary"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestInstallers: a disc laid out like a DOS/Windows 95 hybrid release,
// whose root INSTALL.BAT is a copy of a subfolder's that calls programs
// only there.
func TestInstallers(t *testing.T) {
	bat := func(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }
	disc := map[string][]byte{
		"AUTORUN.EXE":            pe(4, 0),
		"SETUP.EXE":              pe(4, 0),
		"INSTALL.BAT":            bat("@echo off\nDEICE.EXE\nif ERRORLEVEL == 1 GOTO END\nGAME_SE.EXE\n:END\n"),
		"GAME/DEICE.EXE":         exe("MZ", nil),
		"GAME/INSTALL.BAT":       bat("@echo off\nDEICE.EXE\nif ERRORLEVEL == 1 GOTO END\nGAME_SE.EXE\n:END\n"),
		"GAME/CD/SETUP.BAT":      bat("@xxsetup -cdrom\n"),
		"GAME/CD/XXSETUP.EXE":    exe("MZ", nil),
		"GAME/BONUS/INSTALL.BAT": bat("cls\nmd c:\\bonus\ncopy *.* c:\\bonus\n"),
		"WIN31/SETUP.EXE":        ne(3, 10),
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "disc.iso"), isoTree(t, disc), 0o644)
	os.WriteFile(filepath.Join(dir, "INSTALL.EXE"), exe("MZ", nil), 0o644)

	str := func(is []Installer) []string {
		var out []string
		for _, i := range is {
			out = append(out, i.Disc+":"+i.Path)
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		plats []Platform
		want  []string
	}{
		{"dos", []Platform{DOS}, []string{":INSTALL.EXE", "disc.iso:GAME/INSTALL.BAT", "disc.iso:GAME/BONUS/INSTALL.BAT", "disc.iso:GAME/CD/SETUP.BAT"}},
		{"shell", []Platform{Win16, DOS}, []string{"disc.iso:WIN31/SETUP.EXE", ":INSTALL.EXE", "disc.iso:GAME/INSTALL.BAT", "disc.iso:GAME/BONUS/INSTALL.BAT", "disc.iso:GAME/CD/SETUP.BAT"}},
		{"os", []Platform{Win32}, []string{"disc.iso:SETUP.EXE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := str(Installers(dir, tc.plats...)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestInstallersWin16Root: on a Windows 9x image a 16-bit SETUP in the disc's
// root comes before a 32-bit one in a subfolder (a bundled extra's).
func TestInstallersWin16Root(t *testing.T) {
	dir := t.TempDir()
	disc := map[string][]byte{
		"SETUP.EXE":             ne(3, 10),
		"EXTRA/SETUP/SETUP.EXE": pe(4, 0),
	}
	os.WriteFile(filepath.Join(dir, "disc.iso"), isoTree(t, disc), 0o644)
	var got []string
	for _, i := range Installers(dir, Win32, Win16, DOS) {
		got = append(got, i.Path)
	}
	if want := []string{"SETUP.EXE", "EXTRA/SETUP/SETUP.EXE"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestInstallersDepthFirst: a SETUP in the disc's root is the game's, and
// comes before an INSTALL in a subfolder (a bundled extra's).
func TestInstallersDepthFirst(t *testing.T) {
	dir := t.TempDir()
	disc := map[string][]byte{
		"SETUP.EXE":         pe(4, 0),
		"EXTRA/INSTALL.EXE": pe(4, 0),
	}
	os.WriteFile(filepath.Join(dir, "disc.iso"), isoTree(t, disc), 0o644)
	var got []string
	for _, i := range Installers(dir, Win32) {
		got = append(got, i.Path)
	}
	if want := []string{"SETUP.EXE", "EXTRA/INSTALL.EXE"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBatchRunnable(t *testing.T) {
	for _, tc := range []struct {
		text     string
		siblings []string
		want     bool
	}{
		{"@echo off\r\nDEICE.EXE\r\n", []string{"DEICE.EXE"}, true},
		{"@echo off\r\nDEICE.EXE\r\n", []string{"INSTALL.BAT"}, false},
		{"deice\r\n", []string{"DEICE.COM"}, true},
		{"deice\r\n", []string{"DEICE.TXT"}, false},
		{"d:\r\ncd\\game\r\ncall setup\r\n", []string{"SETUP.BAT"}, true},
		{"c:\\game\\setup.exe\r\n", nil, true},
		{"md c:\\game\r\ncopy *.* c:\\game\r\n", nil, true},
		{"rem nothing\r\n", nil, true},
	} {
		if got := batchRunnable(tc.text, tc.siblings); got != tc.want {
			t.Errorf("batchRunnable(%q, %q) = %v, want %v", tc.text, tc.siblings, got, tc.want)
		}
	}
}

// isoTree builds an ISO 9660 image holding files (slash-separated paths,
// directories implied), a sector per directory.
func isoTree(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	const ss = 2048
	le, be := binary.LittleEndian, binary.BigEndian
	both32 := func(b []byte, v uint32) { le.PutUint32(b, v); be.PutUint32(b[4:], v) }
	record := func(lba, size uint32, flags byte, id []byte) []byte {
		r := make([]byte, 33+len(id)+(1-len(id)%2))
		r[0] = byte(len(r))
		both32(r[2:], lba)
		both32(r[10:], size)
		r[25] = flags
		r[32] = byte(len(id))
		copy(r[33:], id)
		return r
	}
	dirs := map[string]bool{"": true}
	for p := range files {
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	var dirList, fileList []string
	for d := range dirs {
		dirList = append(dirList, d)
	}
	for p := range files {
		fileList = append(fileList, p)
	}
	sort.Strings(dirList)
	sort.Strings(fileList)
	lba := map[string]uint32{}
	next := uint32(18)
	for _, d := range dirList {
		lba[d] = next
		next++
	}
	for _, p := range fileList {
		lba[p] = next
		next += uint32((len(files[p]) + ss - 1) / ss)
	}
	img := make([]byte, int(next)*ss)
	pvd := img[16*ss:]
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	pvd[6] = 1
	both32(pvd[80:], next)
	le.PutUint16(pvd[128:], ss)
	be.PutUint16(pvd[130:], ss)
	copy(pvd[156:], record(18, ss, 2, []byte{0}))
	img[17*ss] = 255
	copy(img[17*ss+1:], "CD001")
	parent := func(d string) string {
		if p := path.Dir(d); p != "." {
			return p
		}
		return ""
	}
	for _, d := range dirList {
		buf := img[lba[d]*ss:]
		n := copy(buf, record(lba[d], ss, 2, []byte{0}))
		n += copy(buf[n:], record(lba[parent(d)], ss, 2, []byte{1}))
		var kids []string
		for _, c := range dirList {
			if c != "" && parent(c) == d {
				kids = append(kids, c)
			}
		}
		for _, p := range fileList {
			if parent(p) == d {
				kids = append(kids, p)
			}
		}
		sort.Strings(kids)
		for _, k := range kids {
			if dirs[k] {
				n += copy(buf[n:], record(lba[k], ss, 2, []byte(path.Base(k))))
			} else {
				n += copy(buf[n:], record(lba[k], uint32(len(files[k])), 0, []byte(path.Base(k)+";1")))
			}
		}
	}
	for _, p := range fileList {
		copy(img[lba[p]*ss:], files[p])
	}
	return img
}
