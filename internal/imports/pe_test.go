package imports

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// testPE builds a PE32 file with one import descriptor for dll, taking
// ExitProcess by name and ordinal 5.
func testPE(dll string) []byte {
	le := binary.LittleEndian
	b := make([]byte, 0x400)
	copy(b, "MZ")
	le.PutUint32(b[0x3C:], 0x40)
	copy(b[0x40:], "PE\x00\x00")
	c := 0x44
	le.PutUint16(b[c:], 0x14c)
	le.PutUint16(b[c+2:], 1)    // sections
	le.PutUint16(b[c+16:], 224) // optional header size
	o := c + 20
	le.PutUint16(b[o:], 0x10b)
	le.PutUint16(b[o+48:], 4)
	le.PutUint16(b[o+68:], 2)
	le.PutUint32(b[o+92:], 16)
	le.PutUint32(b[o+96+8:], 0x1000) // import directory RVA
	le.PutUint32(b[o+96+12:], 40)
	s := o + 224
	le.PutUint32(b[s+8:], 0x200)
	le.PutUint32(b[s+12:], 0x1000)
	le.PutUint32(b[s+16:], 0x200)
	le.PutUint32(b[s+20:], 0x200)
	d := 0x200
	le.PutUint32(b[d:], 0x1040)    // OriginalFirstThunk
	le.PutUint32(b[d+12:], 0x1080) // Name
	le.PutUint32(b[d+16:], 0x1040)
	le.PutUint32(b[d+0x40:], 0x1090)
	le.PutUint32(b[d+0x44:], 0x80000005)
	copy(b[d+0x80:], dll)
	copy(b[d+0x92:], "ExitProcess")
	return b
}

func TestParse(t *testing.T) {
	ne := make([]byte, 0x80)
	copy(ne, "MZ")
	binary.LittleEndian.PutUint32(ne[0x3C:], 0x60)
	copy(ne[0x60:], "NE")
	pe := testPE("kernel32.dll")
	tests := []struct {
		name    string
		data    []byte
		format  string
		imports []Import
		err     bool
	}{
		{"pe", pe, "pe", []Import{{DLL: "KERNEL32.DLL", Name: "ExitProcess"}, {DLL: "KERNEL32.DLL", Ordinal: 5, HasOrd: true}}, false},
		{"ne", ne, "ne", nil, false},
		{"garbage", []byte("hello"), "", nil, true},
		{"empty", nil, "", nil, true},
	}
	for _, tc := range tests {
		f, err := Parse(tc.data)
		if (err != nil) != tc.err {
			t.Fatalf("%s: err = %v", tc.name, err)
		}
		if err != nil {
			continue
		}
		if f.Format != tc.format || !reflect.DeepEqual(f.Imports, tc.imports) {
			t.Errorf("%s: got %q %+v", tc.name, f.Format, f.Imports)
		}
	}
}

func TestParseTruncatedNoPanic(t *testing.T) {
	pe := testPE("kernel32.dll")
	for n := 0; n < len(pe); n += 7 {
		Parse(pe[:n])
	}
}

func TestScan(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.dosz")
	out, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	for name, data := range map[string][]byte{
		"GAME.EXE":     testPE("kernel32.dll"),
		"SUB/TOOL.EXE": testPE("kernel32.dll"),
		"DOS.EXE":      []byte("MZ nothing more"),
		"BAD.EXE":      append(testPE("kernel32.dll")[:0x1A0:0x1A0], 0),
		"README.TXT":   []byte("text"),
	} {
		w, _ := zw.Create(name)
		w.Write(data)
	}
	zw.Close()
	out.Close()
	rep, err := Scan(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Exes) != 2 || len(rep.Skip) != 1 || len(rep.DLLs) != 1 {
		t.Fatalf("got %d exes, %d skipped, %d dlls", len(rep.Exes), len(rep.Skip), len(rep.DLLs))
	}
	d := rep.DLLs[0]
	if d.Name != "KERNEL32.DLL" || d.Bundled || len(d.Funcs) != 2 || d.Funcs[0].Used != 2 {
		t.Errorf("dll = %+v", d)
	}
}

func TestScanCached(t *testing.T) {
	dir := t.TempDir()
	cacheDir = func() (string, error) { return dir, nil }
	p := filepath.Join(t.TempDir(), "x.dosz")
	out, _ := os.Create(p)
	zw := zip.NewWriter(out)
	w, _ := zw.Create("GAME.EXE")
	w.Write(testPE("kernel32.dll"))
	zw.Close()
	out.Close()
	a, hit, err := ScanCached(p)
	if err != nil || hit {
		t.Fatalf("first: hit=%v err=%v", hit, err)
	}
	b, hit, err := ScanCached(p)
	ja, _ := json.Marshal(a) // HasOrd is not serialized; what users see is
	jb, _ := json.Marshal(b)
	if err != nil || !hit || string(ja) != string(jb) {
		t.Fatalf("second: hit=%v err=%v same=%v", hit, err, string(ja) == string(jb))
	}
}
