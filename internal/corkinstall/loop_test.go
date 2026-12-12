package corkinstall

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// loopISO builds an image whose root holds SETUP.EXE and LOOP, a directory
// that points back at the root's own extent.
func loopISO(t *testing.T) string {
	t.Helper()
	const rootLBA = 19 // sectors 0-17 system area and descriptors, 18 SETUP.EXE
	secs := make([][]byte, 20)
	for i := range secs {
		secs[i] = make([]byte, sector)
	}
	copy(secs[18], "setup")
	root := bytes.Join([][]byte{
		dirRecord("\x00", true, rootLBA, sector),
		dirRecord("\x01", true, rootLBA, sector),
		dirRecord("SETUP.EXE;1", false, 18, 5),
		dirRecord("LOOP", true, rootLBA, sector),
	}, nil)
	copy(secs[rootLBA], root)
	pvd := make([]byte, sector)
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	pvd[6] = 1
	copy(pvd[156:], dirRecord("\x00", true, rootLBA, sector))
	secs[16] = pvd
	term := make([]byte, sector)
	term[0] = 255
	copy(term[1:], "CD001")
	secs[17] = term
	p := filepath.Join(t.TempDir(), "loop.iso")
	if err := os.WriteFile(p, bytes.Join(secs, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A directory that is its own ancestor must end a walk with an error, not
// recurse for ever.
func TestIsoFSLoop(t *testing.T) {
	img, closeFn, err := openISO(loopISO(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	f := isoFS{img}

	done := make(chan error, 1)
	go func() {
		done <- fs.WalkDir(f, ".", func(_ string, _ fs.DirEntry, err error) error { return err })
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Errorf("WalkDir error = %v, want a directory loop", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("WalkDir does not end on a directory loop")
	}
}
