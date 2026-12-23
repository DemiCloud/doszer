package trace

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestReadInput(t *testing.T) {
	d := t.TempDir()
	ok := filepath.Join(d, "a.inp")
	os.WriteFile(ok, []byte("0 1 2 1\n"), 0o644)
	if b, err := ReadInput(ok); err != nil || string(b) != "0 1 2 1\n" {
		t.Errorf("ok: %q %v", b, err)
	}
	if b, err := ReadInput(""); err != nil || b != nil {
		t.Errorf("none: %q %v", b, err)
	}
	if _, err := ReadInput(filepath.Join(d, "missing")); err == nil {
		t.Error("missing file accepted")
	}
	big := filepath.Join(d, "big.inp")
	os.WriteFile(big, make([]byte, maxInput+1), 0o644)
	if _, err := ReadInput(big); err == nil {
		t.Error("oversized file accepted")
	}
}

func TestParseShots(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"", "", false},
		{"10,200,e", "10 200 e", false},
		{" 1, 50 300 E ", "1 50 300 e", false},
		{"007,7", "7", false},
		{"0", "", true},
		{"x", "", true},
		{"1,2,3,4,5,6,7,8,9", "", true},
	} {
		got, err := ParseShots(c.in)
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("ParseShots(%q) = %q, %v", c.in, got, err)
		}
	}
}

func TestDecodePPM(t *testing.T) {
	ppm := append([]byte("P6\n2 1\n255\n"), 1, 2, 3, 250, 251, 252)
	img, err := DecodePPM(bytes.NewReader(ppm))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	back, err := png.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := back.At(1, 0).RGBA()
	if back.Bounds().Dx() != 2 || r>>8 != 250 || g>>8 != 251 || bl>>8 != 252 {
		t.Errorf("pixel = %d %d %d", r>>8, g>>8, bl>>8)
	}
	if _, err := DecodePPM(bytes.NewReader(ppm[:15])); err == nil {
		t.Error("short PPM accepted")
	}
	if _, err := DecodePPM(bytes.NewReader([]byte("P5\n1 1\n255\nx"))); err == nil {
		t.Error("P5 accepted")
	}
}
