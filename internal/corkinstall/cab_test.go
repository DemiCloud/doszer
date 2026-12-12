package corkinstall

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type tfile struct {
	name string
	data []byte
}

func cabSum(b []byte, sum uint32) uint32 {
	for len(b) >= 4 {
		sum ^= binary.LittleEndian.Uint32(b)
		b = b[4:]
	}
	var t uint32
	switch len(b) {
	case 3:
		t = uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])
	case 2:
		t = uint32(b[0])<<8 | uint32(b[1])
	case 1:
		t = uint32(b[0])
	}
	return sum ^ t
}

// makeCab builds a one-folder cabinet (method 0 stored, 1 MSZIP); copied
// from cork-install/extract/cab_test.go without the LZX option.
func makeCab(files []tfile, method uint16, reserve bool) []byte {
	var all []byte
	for _, f := range files {
		all = append(all, f.data...)
	}
	var blocks [][]byte
	var ulens []int
	prev := []byte(nil)
	for off := 0; off < len(all) || off == 0; off += 32768 {
		end := min(off+32768, len(all))
		chunk := all[off:end]
		if method == 1 {
			var b bytes.Buffer
			b.WriteString("CK")
			w, _ := flate.NewWriterDict(&b, flate.DefaultCompression, prev)
			w.Write(chunk)
			w.Close()
			blocks = append(blocks, b.Bytes())
			prev = chunk
		} else {
			blocks = append(blocks, chunk)
		}
		ulens = append(ulens, len(chunk))
		if end == len(all) {
			break
		}
	}
	rs := 0
	if reserve {
		rs = 3
	}
	var ftab []byte
	uoff := 0
	for _, f := range files {
		var e [16]byte
		binary.LittleEndian.PutUint32(e[0:], uint32(len(f.data)))
		binary.LittleEndian.PutUint32(e[4:], uint32(uoff))
		ftab = append(ftab, e[:]...)
		ftab = append(ftab, f.name...)
		ftab = append(ftab, 0)
		uoff += len(f.data)
	}
	hdr := 36
	if reserve {
		hdr += 4 + 5
	}
	coffFiles := hdr + 8
	coffData := coffFiles + len(ftab)
	var out bytes.Buffer
	h := make([]byte, 36)
	copy(h, "MSCF")
	binary.LittleEndian.PutUint32(h[16:], uint32(coffFiles))
	h[24], h[25] = 3, 1
	binary.LittleEndian.PutUint16(h[26:], 1)
	binary.LittleEndian.PutUint16(h[28:], uint16(len(files)))
	if reserve {
		binary.LittleEndian.PutUint16(h[30:], 4)
	}
	out.Write(h)
	if reserve {
		out.Write([]byte{5, 0, 0, byte(rs)})
		out.Write(make([]byte, 5))
	}
	var fo [8]byte
	binary.LittleEndian.PutUint32(fo[0:], uint32(coffData))
	binary.LittleEndian.PutUint16(fo[4:], uint16(len(blocks)))
	binary.LittleEndian.PutUint16(fo[6:], method)
	out.Write(fo[:])
	out.Write(ftab)
	for i, blk := range blocks {
		var bh [4]byte
		binary.LittleEndian.PutUint16(bh[0:], uint16(len(blk)))
		binary.LittleEndian.PutUint16(bh[2:], uint16(ulens[i]))
		var s [4]byte
		binary.LittleEndian.PutUint32(s[:], cabSum(bh[:], cabSum(blk, 0)))
		out.Write(s[:])
		out.Write(bh[:])
		out.Write(make([]byte, rs))
		out.Write(blk)
	}
	b := out.Bytes()
	binary.LittleEndian.PutUint32(b[8:], uint32(len(b)))
	return b
}

// rootISO builds an image holding the given files at its root.
func rootISO(t *testing.T, label string, files map[string][]byte) string {
	t.Helper()
	sectors := make([][]byte, 18)
	for i := range sectors {
		sectors[i] = make([]byte, sector)
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	recs := [][]byte{dirRecord("\x00", true, 0, 0), dirRecord("\x01", true, 0, 0)}
	for _, n := range names {
		b := files[n]
		lba := uint32(len(sectors))
		for off := 0; off < len(b) || off == 0; off += sector {
			s := make([]byte, sector)
			copy(s, b[off:min(off+sector, len(b))])
			sectors = append(sectors, s)
		}
		recs = append(recs, dirRecord(strings.ToUpper(n)+";1", false, lba, uint32(len(b))))
	}
	root := bytes.Join(recs, nil)
	rootLBA := uint32(len(sectors))
	s := make([]byte, sector)
	copy(s, root)
	sectors = append(sectors, s)
	pvd := make([]byte, sector)
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	pvd[6] = 1
	field := pvd[40:72]
	for i := range field {
		field[i] = ' '
	}
	copy(field, label)
	copy(pvd[156:], dirRecord("\x00", true, rootLBA, uint32(len(root))))
	sectors[16] = pvd
	term := make([]byte, sector)
	term[0] = 255
	copy(term[1:], "CD001")
	sectors[17] = term
	p := filepath.Join(t.TempDir(), "disc.iso")
	if err := os.WriteFile(p, bytes.Join(sectors, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// cabEntry is one [[file]] of a CAB manifest.
type cabEntry struct {
	media int
	from  string
	to    string
	data  []byte
}

// cabManifest writes a manifest with the given media identities (disc n
// has identities[n-1]; "" for none), archive glob and files.
func cabManifest(t *testing.T, identities []string, archive string, files []cabEntry) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("schema_version = 1\n")
	for i, id := range identities {
		fmt.Fprintf(&b, "\n[[media]]\ndisc = %d\nlabel = \"EXAMPLE%d\"\n", i+1, i+1)
		if id != "" {
			fmt.Fprintf(&b, "identity = %q\n", id)
		}
	}
	fmt.Fprintf(&b, "\n[source]\nextractor = \"cab\"\narchive = %q\n", archive)
	for _, f := range files {
		fmt.Fprintf(&b, "\n[[file]]\nmedia = %d\nfrom = %q\nto = %q\nsize = %d\nsha256 = %q\n",
			f.media, f.from, f.to, len(f.data), sum(f.data))
	}
	p := filepath.Join(t.TempDir(), "manifest.toml")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func checkNothingLeft(t *testing.T, out string) {
	t.Helper()
	if _, err := os.Stat(out); err == nil {
		t.Error("output left behind")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".doszer-install-*"))
	if len(left) > 0 {
		t.Errorf("staging left behind: %v", left)
	}
}

func checkTree(t *testing.T, out string, files []cabEntry) {
	t.Helper()
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(f.to)))
		if err != nil || !bytes.Equal(got, f.data) {
			t.Errorf("%s = %d bytes, %v; want %d bytes", f.to, len(got), err, len(f.data))
		}
	}
}

func noise(n int) []byte {
	b := make([]byte, n)
	x := uint32(1)
	for i := range b {
		x = x*1664525 + 1013904223
		b[i] = byte(x>>24) ^ byte(i/5)
	}
	return b
}

func TestRunCab(t *testing.T) {
	readme := []byte("Example Game readme\r\n")
	big := noise(70000)
	one := []byte("one")
	two := []byte("two")

	single := []cabEntry{
		{1, "Game/readme.txt", "Game/README.TXT", readme},
		{1, "data/big.bin", "Game/Data/big.bin", big},
	}
	singleCab := func(method uint16) []byte {
		return makeCab([]tfile{{"Game\\Readme.txt", readme}, {"Data\\big.bin", big}}, method, false)
	}
	for _, method := range []uint16{0, 1} {
		t.Run(fmt.Sprintf("single method %d", method), func(t *testing.T) {
			disc := rootISO(t, "EXAMPLE", map[string][]byte{"setup.cab": singleCab(method)})
			man := cabManifest(t, []string{identityOf(t, disc)}, "setup.cab", single)
			out := filepath.Join(t.TempDir(), "out")
			rep, err := Run(Options{Manifest: man, Discs: []string{disc}, Out: out})
			if err != nil {
				t.Fatal(err)
			}
			if rep.Files != 2 || !strings.HasPrefix(rep.Hash, "sha256:") {
				t.Errorf("report = %+v", rep)
			}
			checkTree(t, out, single)
		})
	}

	t.Run("cabinet set", func(t *testing.T) {
		disc := rootISO(t, "EXAMPLE", map[string][]byte{
			"Setup1.cab": makeCab([]tfile{{"a\\one.dat", one}}, 1, false),
			"Setup2.cab": makeCab([]tfile{{"Two.dat", two}}, 0, true),
			"Other.cab":  makeCab([]tfile{{"x.dat", []byte("x")}}, 0, false),
		})
		files := []cabEntry{
			{1, "a/one.dat", "Game/one.dat", one},
			{1, "two.dat", "Game/two.dat", two},
		}
		man := cabManifest(t, []string{identityOf(t, disc)}, "Setup?.cab", files)
		out := filepath.Join(t.TempDir(), "out")
		if _, err := Run(Options{Manifest: man, Discs: []string{disc}, Out: out}); err != nil {
			t.Fatal(err)
		}
		checkTree(t, out, files)
		if _, err := os.Stat(filepath.Join(out, "Game", "x.dat")); err == nil {
			t.Error("file from non-matching cabinet installed")
		}
	})

	d1 := rootISO(t, "EXAMPLE1", map[string][]byte{"data1.cab": makeCab([]tfile{{"one.dat", one}}, 1, false)})
	d2 := rootISO(t, "EXAMPLE2", map[string][]byte{"data1.cab": makeCab([]tfile{{"two.dat", two}}, 0, false)})
	multi := []cabEntry{
		{1, "one.dat", "Game/one.dat", one},
		{2, "two.dat", "Game/two.dat", two},
	}
	ids := []string{identityOf(t, d1), identityOf(t, d2)}

	t.Run("two discs", func(t *testing.T) {
		man := cabManifest(t, ids, "data1.cab", multi)
		out := filepath.Join(t.TempDir(), "out")
		if _, err := Run(Options{Manifest: man, Discs: []string{d1, d2}, Out: out}); err != nil {
			t.Fatal(err)
		}
		checkTree(t, out, multi)
	})
	t.Run("two discs, next disc", func(t *testing.T) {
		man := cabManifest(t, ids, "data1.cab", multi)
		out := filepath.Join(t.TempDir(), "out")
		var asked []int
		next := func(n int) (string, error) { asked = append(asked, n); return d2, nil }
		if _, err := Run(Options{Manifest: man, Discs: []string{d1}, Out: out, NextDisc: next}); err != nil {
			t.Fatal(err)
		}
		if len(asked) != 1 || asked[0] != 2 {
			t.Errorf("asked for %v", asked)
		}
		checkTree(t, out, multi)
	})

	// Failures: each must leave neither output nor staging behind.
	corrupt := makeCab([]tfile{{"one.dat", one}}, 0, false)
	corrupt[len(corrupt)-1] ^= 0xff
	bad := rootISO(t, "EXAMPLE1", map[string][]byte{"data1.cab": corrupt})
	evil := rootISO(t, "EXAMPLE", map[string][]byte{"data1.cab": makeCab([]tfile{{"..\\evil.dat", one}}, 0, false)})
	abs := rootISO(t, "EXAMPLE", map[string][]byte{"data1.cab": makeCab([]tfile{{"\\evil.dat", one}}, 0, false)})
	// cork-install strips a leading backslash, so the entry lands inside
	// Out as a normal relative name.
	t.Run("absolute entry stays inside", func(t *testing.T) {
		parent := t.TempDir()
		out := filepath.Join(parent, "out")
		files := []cabEntry{{1, "evil.dat", "Game/evil.dat", one}}
		man := cabManifest(t, []string{identityOf(t, abs)}, "data1.cab", files)
		if _, err := Run(Options{Manifest: man, Discs: []string{abs}, Out: out}); err != nil {
			t.Fatal(err)
		}
		checkTree(t, out, files)
		if _, err := os.Stat(filepath.Join(parent, "evil.dat")); err == nil {
			t.Error("file escaped Out")
		}
	})

	fails := []struct {
		name  string
		ids   []string
		files []cabEntry
		discs []string
		arch  string
	}{
		{"wrong order", ids, multi, []string{d2, d1}, "data1.cab"},
		{"corrupt cab", []string{identityOf(t, bad)}, multi[:1], []string{bad}, "data1.cab"},
		{"dotdot entry", []string{identityOf(t, evil)}, []cabEntry{{1, "evil.dat", "Game/evil.dat", one}}, []string{evil}, "data1.cab"},
		{"dotdot entry by name", []string{identityOf(t, evil)}, []cabEntry{{1, "../evil.dat", "Game/evil.dat", one}}, []string{evil}, "data1.cab"},
	}
	for _, tt := range fails {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			out := filepath.Join(parent, "sub", "out")
			if err := os.Mkdir(filepath.Dir(out), 0o755); err != nil {
				t.Fatal(err)
			}
			man := cabManifest(t, tt.ids, tt.arch, tt.files)
			_, err := Run(Options{Manifest: man, Discs: tt.discs, Out: out})
			if err == nil {
				t.Fatal("no error")
			}
			t.Log(err)
			if tt.name == "wrong order" && !strings.Contains(strings.ToLower(err.Error()), "identity") {
				t.Errorf("error = %v, want identity", err)
			}
			checkNothingLeft(t, out)
			var stray []string
			filepath.Walk(parent, func(p string, fi os.FileInfo, err error) error {
				if err == nil && !fi.IsDir() {
					stray = append(stray, p)
				}
				return nil
			})
			if len(stray) > 0 {
				t.Errorf("files written: %v", stray)
			}
		})
	}
}
