package corkinstall

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/iso9660"
)

const sector = 2048

func dirRecord(id string, isDir bool, lba, size uint32) []byte {
	total := 33 + len(id)
	if total%2 != 0 {
		total++
	}
	rec := make([]byte, total)
	rec[0] = byte(total)
	binary.LittleEndian.PutUint32(rec[2:], lba)
	binary.BigEndian.PutUint32(rec[6:], lba)
	binary.LittleEndian.PutUint32(rec[10:], size)
	binary.BigEndian.PutUint32(rec[14:], size)
	if isDir {
		rec[25] = 2
	}
	rec[32] = byte(len(id))
	copy(rec[33:], id)
	return rec
}

// testISO builds an image with SETUP.EXE and DATA/LEVEL1.DAT at the root.
func testISO(t *testing.T, label string, setup, level []byte) string {
	t.Helper()
	sectors := make([][]byte, 18)
	for i := range sectors {
		sectors[i] = make([]byte, sector)
	}
	add := func(b []byte) uint32 {
		s := make([]byte, sector)
		copy(s, b)
		sectors = append(sectors, s)
		return uint32(len(sectors) - 1)
	}
	setupLBA, levelLBA := add(setup), add(level)
	data := bytes.Join([][]byte{
		dirRecord("\x00", true, 0, 0),
		dirRecord("\x01", true, 0, 0),
		dirRecord("LEVEL1.DAT;1", false, levelLBA, uint32(len(level))),
	}, nil)
	dataLBA := add(data)
	root := bytes.Join([][]byte{
		dirRecord("\x00", true, 0, 0),
		dirRecord("\x01", true, 0, 0),
		dirRecord("SETUP.EXE;1", false, setupLBA, uint32(len(setup))),
		dirRecord("DATA", true, dataLBA, uint32(len(data))),
	}, nil)
	rootLBA := add(root)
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

func identityOf(t *testing.T, p string) string {
	t.Helper()
	img, closeFn, err := openISO(p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	id, err := img.Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func writeManifest(t *testing.T, identity, extra string, setup, level []byte) string {
	return writeManifestTo(t, identity, extra, "Game/setup.exe", setup, level)
}

// writeManifestTo is writeManifest with the setup file installed at to.
func writeManifestTo(t *testing.T, identity, extra, to string, setup, level []byte) string {
	t.Helper()
	m := fmt.Sprintf(`schema_version = 1

[[media]]
disc = 1
label = "EXAMPLE"
identity = %q

[source]
extractor = "loose"
archive = "."

[[file]]
from = "setup.exe"
to = %q
size = %d
sha256 = %q

[[file]]
from = "data/level1.dat"
to = "Game/Data/LEVEL1.DAT"
size = %d
sha256 = %q
%s`, identity, to, len(setup), sum(setup), len(level), sum(level), extra)
	p := filepath.Join(t.TempDir(), "manifest.toml")
	if err := os.WriteFile(p, []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRun(t *testing.T) {
	setup, level := []byte("setup-bytes\n"), []byte("level one\n")
	disc := testISO(t, "EXAMPLE", setup, level)
	id := identityOf(t, disc)
	other := testISO(t, "OTHER", setup, level)
	changed := testISO(t, "EXAMPLE", setup, []byte("level two\n"))

	tests := []struct {
		name     string
		identity string
		extra    string
		discs    []string
		want     string // error substring; "" succeeds
		reg      bool
	}{
		{name: "ok", identity: id, discs: []string{disc}},
		{name: "ok, registry", identity: id, discs: []string{disc}, reg: true, extra: `
[[reg]]
key = "HKEY_LOCAL_MACHINE\\Software\\Example"
name = "Path"
type = "string"
value = "C:\\Game"
`},
		{name: "ok, empty dir", identity: id, discs: []string{disc}, extra: `
[[dir]]
to = "Game/SCRATCH"
`},
		{name: "wrong disc", identity: id, discs: []string{other}, want: "identity"},
		{name: "no disc", identity: id, want: "needs 1 disc"},
		{name: "file differs", identity: identityOf(t, changed), discs: []string{changed}, want: "LEVEL1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			man := writeManifest(t, tt.identity, tt.extra, setup, level)
			out := filepath.Join(t.TempDir(), "out")
			rep, err := Run(Options{Manifest: man, Discs: tt.discs, Out: out})
			if tt.want != "" {
				if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.want)) {
					t.Fatalf("error = %v, want containing %q", err, tt.want)
				}
				if _, err := os.Stat(out); err == nil {
					t.Error("output left behind")
				}
				left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".doszer-install-*"))
				if len(left) > 0 {
					t.Errorf("staging left behind: %v", left)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(out, "Game", "Data", "LEVEL1.DAT"))
			if err != nil || !bytes.Equal(got, level) {
				t.Errorf("LEVEL1.DAT = %q, %v", got, err)
			}
			if _, err := os.Stat(filepath.Join(out, "INSTALL.REG")); (err == nil) != tt.reg || rep.Reg != tt.reg {
				t.Errorf("INSTALL.REG present = %v (report %v), want %v", err == nil, rep.Reg, tt.reg)
			}
			if !strings.HasPrefix(rep.Hash, "sha256:") {
				t.Errorf("hash = %q", rep.Hash)
			}
			if tt.name == "ok, empty dir" {
				if fi, err := os.Stat(filepath.Join(out, "Game", "SCRATCH")); err != nil || !fi.IsDir() {
					t.Errorf("Game/SCRATCH not created: %v", err)
				}
				if b, err := os.ReadFile(filepath.Join(out, DirsFile)); err != nil || string(b) != "Game/SCRATCH\n" {
					t.Errorf("%s = %q, %v", DirsFile, b, err)
				}
			}
		})
	}
}

// rawCue rewrites an ISO as a MODE1/2352 BIN with a CUE sheet, returning
// the sheet's path.
func rawCue(t *testing.T, iso string) string {
	t.Helper()
	data, err := os.ReadFile(iso)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for off := 0; off < len(data); off += sector {
		frame := make([]byte, 2352)
		copy(frame[16:], data[off:off+sector])
		raw = append(raw, frame...)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "disc.bin"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	sheet := "FILE \"disc.bin\" BINARY\n  TRACK 01 MODE1/2352\n    INDEX 01 00:00:00\n"
	p := filepath.Join(dir, "disc.cue")
	if err := os.WriteFile(p, []byte(sheet), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunCue(t *testing.T) {
	setup, level := []byte("setup-bytes\n"), []byte("level one\n")
	disc := testISO(t, "EXAMPLE", setup, level)
	cue := rawCue(t, disc)
	if identityOf(t, cue) != identityOf(t, disc) {
		t.Fatal("identity differs between BIN and ISO")
	}
	man := writeManifest(t, identityOf(t, disc), "", setup, level)
	out := filepath.Join(t.TempDir(), "out")
	if _, err := Run(Options{Manifest: man, Discs: []string{cue}, Out: out}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "Game", "Data", "LEVEL1.DAT"))
	if err != nil || !bytes.Equal(got, level) {
		t.Errorf("LEVEL1.DAT = %q, %v", got, err)
	}
	if _, err := Run(Options{Manifest: man, Discs: []string{filepath.Join(t.TempDir(), "x.cue")}, Out: out + "2"}); err == nil {
		t.Error("missing cue accepted")
	}
}

func TestRunNextDisc(t *testing.T) {
	setup, level := []byte("a"), []byte("b")
	disc := testISO(t, "EXAMPLE", setup, level)
	man := writeManifest(t, identityOf(t, disc), "", setup, level)
	var asked []int
	next := func(n int) (string, error) { asked = append(asked, n); return disc, nil }
	if _, err := Run(Options{Manifest: man, Out: filepath.Join(t.TempDir(), "out"), NextDisc: next}); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != 1 {
		t.Errorf("asked for %v", asked)
	}
	empty := func(int) (string, error) { return "", nil }
	if _, err := Run(Options{Manifest: man, Out: filepath.Join(t.TempDir(), "out"), NextDisc: empty}); err == nil || !strings.Contains(err.Error(), "needs 1 disc") {
		t.Errorf("error = %v", err)
	}
}

func TestRunOutputExists(t *testing.T) {
	setup, level := []byte("a"), []byte("b")
	disc := testISO(t, "EXAMPLE", setup, level)
	man := writeManifest(t, identityOf(t, disc), "", setup, level)
	out := t.TempDir()
	if _, err := Run(Options{Manifest: man, Discs: []string{disc}, Out: out}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("error = %v", err)
	}
}

func TestIsoFS(t *testing.T) {
	disc := testISO(t, "EXAMPLE", []byte("s"), []byte("l"))
	img, closeFn, err := openISO(disc)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	var _ = iso9660.Entry{}
	f := isoFS{img}
	for _, name := range []string{"setup.exe", "Data/level1.dat", "DATA"} {
		h, err := f.Open(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		h.Close()
	}
	if _, err := f.Open("../x"); err == nil {
		t.Error("invalid path opened")
	}
	if _, err := f.Open("missing"); err == nil {
		t.Error("missing opened")
	}
	ents, err := f.ReadDir(".")
	if err != nil || len(ents) != 2 || ents[0].Name() != "DATA" || !ents[0].IsDir() {
		t.Errorf("ReadDir(.) = %v, %v", ents, err)
	}
	h, _ := f.Open("setup.exe")
	if b, _ := io.ReadAll(h); string(b) != "s" {
		t.Errorf("content %q", b)
	}
}

func TestDescribe(t *testing.T) {
	extra := `
[[component]]
name = "main"
default = true

[[component]]
name = "extras"

[[ini]]
file = "game/game.ini"
section = "Video"
key = "Mode"
value = "${resolution}"

[placeholder.resolution]
description = "Screen mode"
default = "640x480"

[meta]
title = "Example Game"
`
	p := writeManifest(t, "sha256:"+strings.Repeat("0", 64), extra, []byte("a"), []byte("b"))
	title, comps, phs, err := Describe(p)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Example Game" || len(comps) != 2 || comps[0] != (Component{"main", true}) || comps[1].Default {
		t.Errorf("title %q, components %v", title, comps)
	}
	if len(phs) != 1 || phs[0] != (Placeholder{"resolution", "Screen mode", "640x480"}) {
		t.Errorf("placeholders %v", phs)
	}
	if _, _, _, err := Describe(filepath.Join(t.TempDir(), "none.toml")); err == nil {
		t.Error("a missing manifest was described")
	}
}
