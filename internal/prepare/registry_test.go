package prepare

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/fat"
	"github.com/DemiCloud/doszer/internal/w9xreg"
)

// userDAT is a USER.DAT holding HKEY_CURRENT_USER's values (as Windows
// 98 stores strings: without a NUL), under .DEFAULT.
func userDAT(values map[string][2]string) []byte {
	def := &w9xreg.Key{Name: ".DEFAULT"}
	for path, v := range values {
		k := def
		for _, part := range strings.Split(path, `\`) {
			var next *w9xreg.Key
			for _, s := range k.Subkeys {
				if s.Name == part {
					next = s
				}
			}
			if next == nil {
				next = &w9xreg.Key{Name: part}
				k.Subkeys = append(k.Subkeys, next)
			}
			k = next
		}
		k.Values = append(k.Values, w9xreg.Value{Name: v[0], Type: w9xreg.TypeSZ, Data: []byte(v[1])})
	}
	return w9xreg.Encode(&w9xreg.Key{Subkeys: []*w9xreg.Key{def}})
}

// rewrite changes files in the raw image at p, as a session would.
func rewrite(t *testing.T, p string, files map[string][]byte) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	vol, err := fat.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	root, err := vol.Tree()
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	for name, data := range files {
		dir := root
		if d := filepath.ToSlash(filepath.Dir(name)); d != "." {
			dir = lookup(root, d)
		}
		b := data
		dir.Children = filter(dir.Children, func(c *fat.Node) bool { return !c.Is(filepath.Base(name)) })
		n, err := fat.NewFile(dir, filepath.Base(name), int64(len(b)), when, func() (io.Reader, error) { return bytes.NewReader(b), nil })
		if err != nil {
			t.Fatal(err)
		}
		dir.Children = append(dir.Children, n)
	}
	if err := fat.Write(f, vol.Layout(), root); err != nil {
		t.Fatal(err)
	}
}

func TestOSRegistry(t *testing.T) {
	if _, _, err := builtin.Presskey(); err != nil {
		t.Skip(err)
	}
	partly := userDAT(map[string][2]string{
		`Control Panel\Colors`:  {"Background", "0 0 0"},
		`Control Panel\Desktop`: {"Wallpaper", "(None)"},
	})
	full := w9xreg.Encode(&w9xreg.Key{Subkeys: []*w9xreg.Key{{Name: ".DEFAULT", Subkeys: []*w9xreg.Key{{Name: "Control Panel", Subkeys: []*w9xreg.Key{
		{Name: "Colors", Values: []w9xreg.Value{{Name: "Background", Type: w9xreg.TypeSZ, Data: []byte("0 0 0")}}},
		{Name: "Desktop", Values: []w9xreg.Value{
			{Name: "Wallpaper", Type: w9xreg.TypeSZ, Data: []byte("(None)")},
			{Name: "Pattern", Type: w9xreg.TypeSZ, Data: []byte("(None)\x00")},
			{Name: "TileWallpaper", Type: w9xreg.TypeSZ, Data: []byte("0")},
		}},
	}}}}}})

	for _, tt := range []struct {
		name    string
		written []byte // USER.DAT the session leaves; nil: it doesn't run
		err     string
	}{
		{"imported", full, ""},
		{"partly", partly, "Desktop Pattern; HKEY_CURRENT_USER\\Control Panel\\Desktop TileWallpaper"},
		{"not shut down", nil, "didn't shut down"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			in := filepath.Join(dir, "win98.img")
			files := win9xFiles()
			files["WINDOWS/USER.DAT"] = string(userDAT(nil))
			os.WriteFile(in, win9xImage(t, files), 0o644)
			out := filepath.Join(dir, "win98-games.img")
			defer func(b func(string, []RegFile) error) { bootRegistry = b }(bootRegistry)
			bootRegistry = func(img string, regs []RegFile) error {
				if len(regs) != 1 || !bytes.Equal(regs[0].Data, []byte(BlackDesktop)) {
					t.Errorf("booted with %v", regs)
				}
				if tt.written == nil {
					return errorString("Windows didn't shut down")
				}
				rewrite(t, img, map[string][]byte{"WINDOWS/USER.DAT": tt.written, "WINDOWS/WIN386.SWP": []byte("swap"), "COMMAND.PIF": []byte("pif")})
				return nil
			}
			rep, err := OS(OSOptions{Input: in, Output: out, Reg: []RegFile{{"black desktop", []byte(BlackDesktop)}}})
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				if _, err := os.Stat(out); err == nil {
					t.Error("output written")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			f, _ := readFAT(t, out)
			if b, _ := fs.ReadFile(f, "WINDOWS/USER.DAT"); !bytes.Equal(b, full) {
				t.Error("USER.DAT isn't the session's")
			}
			if _, err := fs.Stat(f, "WINDOWS/WIN386.SWP"); err == nil {
				t.Error("the session's swap file kept")
			}
			found, pif := false, false
			for _, c := range rep.Changes {
				found = found || c.Action == "imported" && c.Path == "black desktop" && strings.HasPrefix(c.Why, "4 registry values")
				pif = pif || c.Action == "added" && c.Path == "COMMAND.PIF" && c.Why == "by the registry boot"
			}
			if !found || !pif {
				t.Errorf("changes = %v", rep.Changes)
			}
			left, _ := filepath.Glob(filepath.Join(dir, ".doszer-*"))
			if len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestRegValues(t *testing.T) {
	for _, tt := range []struct {
		reg  string
		n    int
		fail bool
	}{
		{BlackDesktop, 4, false},
		{"REGEDIT4\r\n\r\n[HKEY_CLASSES_ROOT\\.gam]\r\n@=\"Game\"\r\n", 1, false},
		{"REGEDIT4\r\n\r\n[HKEY_DYN_DATA\\x]\r\n\"a\"=\"b\"\r\n", 0, true},
		{"not a reg file", 0, true},
	} {
		vs, err := regValues([]RegFile{{"t.reg", []byte(tt.reg)}})
		if (err != nil) != tt.fail || len(vs) != tt.n {
			t.Errorf("regValues(%q) = %d values, %v", tt.reg, len(vs), err)
		}
	}
}
