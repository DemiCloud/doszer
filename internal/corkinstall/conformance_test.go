package corkinstall

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/DemiCloud/cork-install/manifest"

	"github.com/DemiCloud/doszer/internal/w9xreg"
)

// vectors are Cork's conformance vectors (see testdata/cork-install/README.md):
// each directory holds manifest.toml and either ERROR (substrings the error
// must contain), or expected/ and HASH (when it has a source/ of disc 1's
// files), or only expected/INSTALL.REG.
const vectors = "testdata/cork-install"

func vectorDirs(t *testing.T) []string {
	t.Helper()
	ms, err := filepath.Glob(filepath.Join(vectors, "*", "manifest.toml"))
	if err != nil || len(ms) == 0 {
		t.Fatalf("no vectors: %v", err)
	}
	dirs := make([]string, len(ms))
	for i, m := range ms {
		dirs[i] = filepath.Dir(m)
	}
	return dirs
}

func parseVector(dir string) (*manifest.Manifest, error) {
	f, err := os.Open(filepath.Join(dir, "manifest.toml"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return manifest.Parse(f)
}

// vectorSource returns disc 1's files: source/, or source.list's lines, each
// a path and a quoted Go string of its content; ok is false with neither.
func vectorSource(t *testing.T, dir string) (fs.FS, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "source.list"))
	if err != nil {
		st, err := os.Stat(filepath.Join(dir, "source"))
		if err != nil || !st.IsDir() {
			return nil, false
		}
		return os.DirFS(filepath.Join(dir, "source")), true
	}
	files := fstest.MapFS{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		name, quoted, ok := strings.Cut(line, " ")
		content, err := strconv.Unquote(quoted)
		if !ok || err != nil {
			t.Fatalf("%s/source.list: bad line %q", dir, line)
		}
		files[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return files, true
}

// TestVectorReplay replays every vector with a source through replayFS and
// compares the folder it writes with expected/ and the hash with HASH.
func TestVectorReplay(t *testing.T) {
	for _, dir := range vectorDirs(t) {
		src, ok := vectorSource(t, dir)
		if !ok {
			continue
		}
		t.Run(filepath.Base(dir), func(t *testing.T) {
			m, err := parseVector(dir)
			want, werr := os.ReadFile(filepath.Join(dir, "ERROR"))
			out := filepath.Join(t.TempDir(), "out")
			var rep *Report
			if err == nil {
				rep, err = replayFS(m, []fs.FS{src}, Options{Out: out})
			}
			if werr == nil {
				if err == nil {
					t.Fatal("expected an error, got none")
				}
				for _, sub := range strings.Split(strings.TrimSpace(string(want)), "\n") {
					if !strings.Contains(err.Error(), sub) {
						t.Errorf("error %q lacks %q", err, sub)
					}
				}
				if _, err := os.Stat(out); err == nil {
					t.Error("output left behind")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			exp := filepath.Join(dir, "expected")
			seen := map[string]bool{}
			err = filepath.WalkDir(exp, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(exp, p)
				seen[filepath.ToSlash(rel)] = true
				a, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				b, err := os.ReadFile(filepath.Join(out, rel))
				if err != nil {
					t.Errorf("missing output %s", rel)
				} else if !bytes.Equal(a, b) {
					t.Errorf("%s differs\ngot  %q\nwant %q", rel, b, a)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			err = filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(out, p)
				if !seen[filepath.ToSlash(rel)] {
					t.Errorf("unexpected output %s", rel)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			hash, err := os.ReadFile(filepath.Join(dir, "HASH"))
			if err != nil {
				t.Fatal(err)
			}
			if h := strings.TrimSpace(string(hash)); rep.Hash != h {
				t.Errorf("hash %s, want %s", rep.Hash, h)
			}
			if rep.Files != len(seen) {
				t.Errorf("report counts %d files, expected/ holds %d", rep.Files, len(seen))
			}
		})
	}
}

// TestVectorRegistry reads each vector's expected INSTALL.REG with doszer's
// own reader (w9xreg, what prepare imports into a Windows 9x image) and
// checks it holds exactly the manifest's registry values, with the types
// and data the manifest gives.
func TestVectorRegistry(t *testing.T) {
	for _, dir := range vectorDirs(t) {
		data, err := os.ReadFile(filepath.Join(dir, "expected", "INSTALL.REG"))
		if err != nil {
			continue
		}
		t.Run(filepath.Base(dir), func(t *testing.T) {
			m, err := parseVector(dir)
			if err != nil {
				t.Fatal(err)
			}
			groups, err := w9xreg.ParseReg(data)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]w9xreg.Value{}
			for _, g := range groups {
				for _, e := range g.Entries {
					if e.Value != nil {
						got[regID(g.Root+`\`+e.Key, e.Value.Name)] = *e.Value
					}
				}
			}
			defaults := map[string]string{}
			for k, p := range m.Placeholder {
				defaults[k] = p.Default
			}
			if len(got) != len(m.Reg) {
				t.Errorf("INSTALL.REG holds %d values, the manifest has %d", len(got), len(m.Reg))
			}
			for _, r := range m.Reg {
				wantType, wantData := regValue(t, r, defaults)
				v, ok := got[regID(r.Key, r.Name)]
				if !ok {
					t.Errorf("%s %q: missing", r.Key, r.Name)
					continue
				}
				if v.Type != wantType || !bytes.Equal(v.Data, wantData) {
					t.Errorf("%s %q: type %d data %x, want type %d data %x", r.Key, r.Name, v.Type, v.Data, wantType, wantData)
				}
			}
		})
	}
}

// regID identifies a value; keys and names compare without regard to case,
// and "@" names a key's default value.
func regID(key, name string) string {
	if name == "@" {
		name = ""
	}
	return strings.ToLower(key) + "\x00" + strings.ToLower(name)
}

// regValue is the type and data of r on Windows 9x: strings in the ANSI
// code page (ASCII here), NUL-terminated, a multi-string ended by an extra
// NUL.
func regValue(t *testing.T, r manifest.Reg, defaults map[string]string) (uint32, []byte) {
	t.Helper()
	expand := func(s string) string {
		s, err := manifest.Expand(s, defaults)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	switch r.Type {
	case "string", "expand_string":
		typ := uint32(w9xreg.TypeSZ)
		if r.Type == "expand_string" {
			typ = w9xreg.TypeExpandSZ
		}
		return typ, append([]byte(expand(r.Value.(string))), 0)
	case "multi_string":
		var b []byte
		for _, s := range r.Value.([]any) {
			b = append(append(b, expand(s.(string))...), 0)
		}
		if len(b) == 0 {
			return w9xreg.TypeMultiSZ, []byte{0} // no strings: one NUL, as REGEDIT exports
		}
		return w9xreg.TypeMultiSZ, append(b, 0)
	case "dword":
		return w9xreg.TypeDWORD, binary.LittleEndian.AppendUint32(nil, uint32(r.Value.(int64)))
	case "binary":
		b, err := hex.DecodeString(r.Value.(string))
		if err != nil {
			t.Fatal(err)
		}
		return w9xreg.TypeBinary, b
	}
	t.Fatalf("unknown registry type %q", r.Type)
	return 0, nil
}
