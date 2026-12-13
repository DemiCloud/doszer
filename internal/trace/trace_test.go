package trace

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "g.dosz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for n, c := range files {
		w, _ := zw.Create(n)
		io.WriteString(w, c)
	}
	zw.Close()
	f.Close()
	return p
}

func readZip(t *testing.T, p, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == name {
			rc, _ := f.Open()
			defer rc.Close()
			b, _ := io.ReadAll(rc)
			return string(b)
		}
	}
	t.Fatalf("%s not in archive", name)
	return ""
}

func TestInstrument(t *testing.T) {
	src := makeZip(t, map[string]string{
		"WINDOWS.BAT": "@ECHO OFF\r\nSTART /W RUNDLL X.DLL,Y 640x480x8\r\nCD \\G\r\nSTART /W G.EXE\r\n",
		"DATA.BIN":    "x",
	})
	dst := filepath.Join(t.TempDir(), "t.dosz")
	if err := Instrument(src, dst, 7); err != nil {
		t.Fatal(err)
	}
	if got := readZip(t, dst, "CORK.TRC"); got != "7" {
		t.Errorf("CORK.TRC = %q", got)
	}
	want := "@ECHO OFF\r\nSTART /W RUNDLL X.DLL,Y 640x480x8\r\nCD \\G\r\nSTART /W G.EXE > C:\\TRACE.TXT\r\n"
	if got := readZip(t, dst, "WINDOWS.BAT"); got != want {
		t.Errorf("WINDOWS.BAT = %q, want %q", got, want)
	}
	if got := readZip(t, dst, "DATA.BIN"); got != "x" {
		t.Errorf("DATA.BIN = %q", got)
	}
}

func TestInstrumentNotCork(t *testing.T) {
	src := makeZip(t, map[string]string{"A.BAT": "x"})
	if err := Instrument(src, filepath.Join(t.TempDir(), "t.dosz"), 1); err == nil {
		t.Fatal("an archive without WINDOWS.BAT was instrumented")
	}
}

func TestSummary(t *testing.T) {
	var b strings.Builder
	b.WriteString("PM OK\r\nT CreateFileA @5\r\n  CreateFileA(\"A.TXT\" access=0x1) = 0xffffffff\r\n")
	for range 30 {
		b.WriteString("T ReadFile @6\r\n  ReadFile(0x5 n=4) = 1\r\n")
	}
	b.WriteString("T MessageBoxA @7\r\n[MessageBox] : oops\r\n")
	got := Summary([]byte(b.String()))
	for _, want := range []string{"@5 CreateFileA(\"A.TXT\"", "@7 [MessageBox] : oops", "often: ReadFile x30", "last call: MessageBoxA @7"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ReadFile(0x5") {
		t.Errorf("summary lists the often-called ReadFile:\n%s", got)
	}
}
