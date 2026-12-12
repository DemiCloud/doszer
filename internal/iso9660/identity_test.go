package iso9660

import (
	"bytes"
	"strings"
	"testing"
)

// identityImage lays out the vector shared with Cork's
// testdata/media-identity/basic.txt: label EXAMPLE_GAME, /SETUP.EXE;1,
// /DATA/Level01.DAT;1, /DATA/README. and an empty /EMPTY.BIN;1.
func identityImage(t *testing.T, label string) *Image {
	t.Helper()
	b := newISOBuilder()
	setup := []byte("setup-bytes\n")
	level := []byte("level one\n")
	readme := []byte("readme\n")
	setupLBA := b.addSector(setup)
	levelLBA := b.addSector(level)
	readmeLBA := b.addSector(readme)
	data := bytes.Join([][]byte{
		dirRecord("\x00", true, 0, 0),
		dirRecord("\x01", true, 0, 0),
		dirRecord("Level01.DAT;1", false, levelLBA, uint32(len(level))),
		dirRecord("README.", false, readmeLBA, uint32(len(readme))),
	}, nil)
	dataLBA := b.addSector(data)
	root := bytes.Join([][]byte{
		dirRecord("\x00", true, 0, 0),
		dirRecord("\x01", true, 0, 0),
		dirRecord("SETUP.EXE;1", false, setupLBA, uint32(len(setup))),
		dirRecord("DATA", true, dataLBA, uint32(len(data))),
		dirRecord("EMPTY.BIN;1", false, 0, 0),
	}, nil)
	rootLBA := b.addSector(root)
	img := b.build(dirRecord("\x00", true, rootLBA, uint32(len(root))))
	field := img[16*sectorSize+40 : 16*sectorSize+72]
	for i := range field {
		field[i] = ' '
	}
	copy(field, label)
	got, err := Open(bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestIdentity(t *testing.T) {
	const want = "sha256:11e6d8ac81d07c754cea155988831f80ce9f548096750ad4076c3f7a5052159e"
	img := identityImage(t, "EXAMPLE_GAME")
	if got := img.Label(); got != "EXAMPLE_GAME" {
		t.Errorf("Label = %q", got)
	}
	got, err := img.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Identity = %s, want %s", got, want)
	}
	other, err := identityImage(t, "Example_Game").Identity()
	if err != nil {
		t.Fatal(err)
	}
	if other == want {
		t.Error("the label's case must change the identity")
	}
}

func TestCheckIdentity(t *testing.T) {
	const id = "sha256:11e6d8ac81d07c754cea155988831f80ce9f548096750ad4076c3f7a5052159e"
	tests := []struct {
		label, want string
		ok          bool
	}{
		{"EXAMPLE_GAME", id, true},
		{"EXAMPLE_GAME", strings.ToUpper(id), true},
		{"EXAMPLE_GAME", "sha256:00", false},
		{"Example_Game", id, false},
	}
	for _, tt := range tests {
		err := identityImage(t, tt.label).CheckIdentity(tt.want)
		if (err == nil) != tt.ok {
			t.Errorf("%s vs %.14s: err = %v, want ok=%v", tt.label, tt.want, err, tt.ok)
		}
	}
}
