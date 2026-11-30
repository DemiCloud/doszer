package icon

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/image/bmp"
)

func TestFromImage(t *testing.T) {
	red, clear := color.NRGBA{255, 0, 0, 255}, color.NRGBA{}
	grad := func(w, h int) *image.NRGBA {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 7, 255})
			}
		}
		return m
	}
	half := image.NewNRGBA(image.Rect(0, 0, 2, 1)) // a block of opaque white and transparent black
	half.SetNRGBA(0, 0, color.NRGBA{255, 255, 255, 255})
	big := image.NewNRGBA(image.Rect(0, 0, 514, 2)) // k = 3: 172 x 1, centred on 172 x 172
	for x := 0; x < 514; x++ {
		big.SetNRGBA(x, 0, red)
		big.SetNRGBA(x, 1, half.NRGBAAt(x%2, 0))
	}
	enc := func(f func(*bytes.Buffer, image.Image) error, img image.Image) []byte {
		var b bytes.Buffer
		if err := f(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	pngEnc := func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) }
	for _, c := range []struct {
		name string
		data []byte
		side int
		at   map[[2]int]color.NRGBA // expected pixels, top-down
	}{
		{"png square", enc(pngEnc, grad(3, 3)), 3, map[[2]int]color.NRGBA{{2, 1}: {2, 1, 7, 255}}},
		{"png wide, centred", enc(pngEnc, grad(4, 2)), 4, map[[2]int]color.NRGBA{{0, 0}: clear, {3, 1}: {3, 0, 7, 255}, {0, 3}: clear}},
		{"png reduced", enc(pngEnc, big), 172, map[[2]int]color.NRGBA{
			// 3 red, 2 white, 1 clear: alpha (2*1275+6)/12 = 213, green
			// 2*255*255 over 1275 = 102; row 0 of 1, at (172-1)/2
			{0, 85}: {255, 102, 102, 213}, {171, 85}: {255, 0, 0, 128} /* only column 513: red and clear */, {0, 84}: clear, {0, 86}: clear,
		}},
		{"gif", enc(func(b *bytes.Buffer, m image.Image) error { return gif.Encode(b, m, nil) }, grad(2, 2)), 2, nil},
		{"jpeg", enc(func(b *bytes.Buffer, m image.Image) error { return jpeg.Encode(b, m, nil) }, grad(8, 8)), 8, nil},
		{"bmp", enc(func(b *bytes.Buffer, m image.Image) error { return bmp.Encode(b, m) }, grad(5, 5)), 5, map[[2]int]color.NRGBA{{4, 3}: {4, 3, 7, 255}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ico, err := Make(bytes.NewReader(c.data), int64(len(c.data)), 3)
			if err != nil {
				t.Fatal(err)
			}
			le := binary.LittleEndian
			if !IsICO(ico) || le.Uint16(ico[4:]) != 1 || int(ico[6]) != c.side%256 || le.Uint16(ico[12:]) != 32 || le.Uint32(ico[18:]) != 22 || int(le.Uint32(ico[14:])) != len(ico)-22 {
				t.Fatalf("header % x", ico[:22])
			}
			img, err := Decode(ico, c.side)
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != c.side {
				t.Fatalf("decoded %v, want %d a side", img.Bounds(), c.side)
			}
			for p, want := range c.at {
				if got := color.NRGBAModel.Convert(img.At(p[0], p[1])).(color.NRGBA); got != want {
					t.Errorf("pixel %v = %v, want %v", p, got, want)
				}
			}
		})
	}
}

// hugePNG is a valid PNG header claiming w x h, with no pixel data.
func hugePNG(w, h uint32) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	b := buf.Bytes()
	binary.BigEndian.PutUint32(b[16:], w)
	binary.BigEndian.PutUint32(b[20:], h)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

// An image's header is checked before it is decoded: a PNG claiming
// 65535x65535 once made build, and the window listing an archive whose
// DOSZ.ICO held one, allocate 16 GB.
func TestHugeImageRefused(t *testing.T) {
	tests := []struct {
		name string
		run  func() error
	}{
		{"FromImage 65535x65535", func() error { _, err := FromImage(hugePNG(65535, 65535)); return err }},
		{"FromImage 4097x1", func() error { _, err := FromImage(hugePNG(maxImageSide+1, 1)); return err }},
		{"ICO with a huge PNG", func() error {
			_, err := Decode(ico([]int{0}, []int{32}, hugePNG(65535, 65535)), 32)
			return err
		}},
	}
	for _, tt := range tests {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := tt.run()
		runtime.ReadMemStats(&after)
		if err == nil || !strings.Contains(err.Error(), "pixels a side") {
			t.Errorf("%s: err = %v", tt.name, err)
		}
		if d := after.TotalAlloc - before.TotalAlloc; d > 1<<20 {
			t.Errorf("%s: allocated %d bytes", tt.name, d)
		}
	}
}
