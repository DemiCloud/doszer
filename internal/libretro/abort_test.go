package libretro

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/builtin"
)

// TestAbort runs a DOS program that makes DOSBox Pure E_Exit (a PIC
// ICW1 with the 4-byte-interval bit, pic.cpp): Run must stop and return
// the abort with DOSBox's message, not run on.
func TestAbort(t *testing.T) {
	if !builtin.Available() {
		t.Skip("no embedded core (make core)")
	}
	// A core can't be loaded twice in a process: run in a child.
	if os.Getenv("DOSZER_TEST_ABORT_CHILD") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAbort$", "-test.v")
		cmd.Env = append(os.Environ(), "DOSZER_TEST_ABORT_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	corePath, sdlLibs, err := builtin.Extract()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDL_VIDEODRIVER", "dummy")
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	dir := t.TempDir()
	content := filepath.Join(dir, "test.dosz")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("DOSBOX.BAT")
	io.WriteString(w, "@echo off\r\nCRASH.COM\r\n")
	w, _ = zw.Create("CRASH.COM")
	w.Write([]byte{0xB0, 0x14, 0xE6, 0x20, 0xB8, 0x00, 0x4C, 0xCD, 0x21}) // mov al,14h; out 20h,al; exit
	zw.Close()
	os.WriteFile(content, buf.Bytes(), 0o644)
	saves, system := filepath.Join(dir, "saves"), filepath.Join(dir, "system")
	os.Mkdir(saves, 0o755)
	os.Mkdir(system, 0o755)

	var lines int
	err = Run(Config{Core: corePath, SDL: sdlLibs, Content: content, SystemDir: system, SaveDir: saves, Title: "test", Frames: 1200,
		Options: map[string]string{"dosbox_pure_menu_time": "0"}, OnLog: func(string) { lines++ }})
	if err != nil && strings.HasPrefix(err.Error(), "SDL2 (needed") {
		t.Skip(err)
	}
	var a *Abort
	if !errors.As(err, &a) {
		t.Fatalf("Run = %v, want an *Abort", err)
	}
	if !strings.Contains(a.Message, "4 byte interval") || a.Frame >= 1200 || len(a.Log) == 0 || lines == 0 {
		t.Fatalf("abort = %+v (%d log lines)", a, lines)
	}
	t.Log(a, "\n", a.Report())
}
