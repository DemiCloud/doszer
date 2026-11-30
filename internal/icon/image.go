package icon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/bmp"
)

// maxImage bounds an image file [icon] may name: a photo-sized PNG or
// JPEG, not a disc image named by mistake.
const maxImage = 64 << 20

// maxImageSide bounds an [icon] image's width and height, and maxICOSide
// an image inside an ICO file: a decoder allocates the whole canvas its
// header claims before reading a pixel, so a 69-byte PNG claiming
// 65535x65535 once cost 16 GB.
const (
	maxImageSide = 4096
	maxICOSide   = 1024
)

// checkSize reads an image's header (image.DecodeConfig) and refuses one
// wider or taller than max, before it is decoded.
func checkSize(data []byte, kind string, max int) error {
	var (
		cfg image.Config
		err error
	)
	r := bytes.NewReader(data)
	switch kind {
	case "PNG":
		cfg, err = png.DecodeConfig(r)
	case "GIF":
		cfg, err = gif.DecodeConfig(r)
	case "JPEG":
		cfg, err = jpeg.DecodeConfig(r)
	case "BMP":
		cfg, err = bmp.DecodeConfig(r)
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s image: %w", kind, err)
	}
	if cfg.Width > max || cfg.Height > max {
		return fmt.Errorf("%s image is %dx%d, more than %d pixels a side", kind, cfg.Width, cfg.Height, max)
	}
	return nil
}

// ImageKind is the image format data begins as (spec §6.8.4): "PNG",
// "GIF", "JPEG", "BMP", or "" for none of them.
func ImageKind(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "PNG"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "GIF"
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "JPEG"
	case bytes.HasPrefix(data, []byte("BM")):
		return "BMP"
	}
	return ""
}

// FromImage converts a PNG, GIF, JPEG or BMP image to DOSZ.ICO (spec
// §6.8.4): reduced to at most 256 pixels a side, centred on a transparent
// square, one 32-bit image.
func FromImage(data []byte) ([]byte, error) {
	var (
		img image.Image
		err error
	)
	kind := ImageKind(data)
	if err := checkSize(data, kind, maxImageSide); err != nil {
		return nil, err
	}
	r := bytes.NewReader(data)
	switch kind {
	case "PNG":
		img, err = png.Decode(r)
	case "GIF":
		img, err = gif.Decode(r) // the first image
	case "JPEG":
		img, err = jpeg.Decode(r)
	case "BMP":
		img, err = bmp.Decode(r)
	default:
		return nil, errors.New("not a PNG, GIF, JPEG or BMP image")
	}
	if err != nil {
		return nil, fmt.Errorf("%s image: %w", kind, err)
	}
	px := pixels(img)
	if px.Rect.Empty() {
		return nil, fmt.Errorf("%s image has no pixels", kind)
	}
	return encodeICO(square(reduce(px))), nil
}

// pixels are img's pixels as 8-bit non-premultiplied RGBA, from its
// samples as stored: a 16-bit sample's high byte, opaque without alpha.
func pixels(img image.Image) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.SetNRGBA(x, y, nrgba(img.At(b.Min.X+x, b.Min.Y+y)))
		}
	}
	return out
}

// nrgba is c as stored, without the rounding a premultiplied conversion
// would add.
func nrgba(c color.Color) color.NRGBA {
	switch c := c.(type) {
	case color.NRGBA:
		return c
	case color.NRGBA64:
		return color.NRGBA{uint8(c.R >> 8), uint8(c.G >> 8), uint8(c.B >> 8), uint8(c.A >> 8)}
	case color.Gray:
		return color.NRGBA{c.Y, c.Y, c.Y, 255}
	case color.Gray16:
		return color.NRGBA{uint8(c.Y >> 8), uint8(c.Y >> 8), uint8(c.Y >> 8), 255}
	case color.RGBA:
		if c.A == 255 {
			return color.NRGBA{c.R, c.G, c.B, 255}
		}
	case color.RGBA64:
		if c.A == 0xFFFF {
			return color.NRGBA{uint8(c.R >> 8), uint8(c.G >> 8), uint8(c.B >> 8), 255}
		}
	}
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

// reduce shrinks img by the smallest whole factor that brings both sides
// to 256 or less, each pixel the alpha-weighted mean of its block.
func reduce(img *image.NRGBA) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	k := (max(w, h) + 255) / 256
	if k <= 1 {
		return img
	}
	ow, oh := (w+k-1)/k, (h+k-1)/k
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	mean := func(s, n uint64) uint8 { return uint8((2*s + n) / (2 * n)) }
	for oy := 0; oy < oh; oy++ {
		for ox := 0; ox < ow; ox++ {
			var r, g, b, a, n uint64
			for y := oy * k; y < min(oy*k+k, h); y++ {
				for x := ox * k; x < min(ox*k+k, w); x++ {
					c := img.NRGBAAt(x, y)
					ca := uint64(c.A)
					r += uint64(c.R) * ca
					g += uint64(c.G) * ca
					b += uint64(c.B) * ca
					a += ca
					n++
				}
			}
			c := color.NRGBA{A: mean(a, n)}
			if a > 0 {
				c.R, c.G, c.B = mean(r, a), mean(g, a), mean(b, a)
			}
			out.SetNRGBA(ox, oy, c)
		}
	}
	return out
}

// square centres img on a transparent square of its longer side.
func square(img *image.NRGBA) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w == h {
		return img
	}
	n := max(w, h)
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	dx, dy := (n-w)/2, (n-h)/2
	for y := 0; y < h; y++ {
		copy(out.Pix[(y+dy)*out.Stride+dx*4:], img.Pix[y*img.Stride:y*img.Stride+w*4])
	}
	return out
}

// encodeICO writes a square image of at most 256 pixels a side as an ICO
// file of one 32-bit DIB image with its mask.
func encodeICO(img *image.NRGBA) []byte {
	n := img.Rect.Dx()
	maskStride := (n + 31) / 32 * 4
	size := 40 + n*n*4 + n*maskStride
	out := make([]byte, 22+size)
	le := binary.LittleEndian
	le.PutUint16(out[2:], 1)
	le.PutUint16(out[4:], 1)
	side := byte(n) // 256 is 0
	out[6], out[7] = side, side
	le.PutUint16(out[10:], 1)
	le.PutUint16(out[12:], 32)
	le.PutUint32(out[14:], uint32(size))
	le.PutUint32(out[18:], 22)
	d := out[22:]
	le.PutUint32(d, 40)
	le.PutUint32(d[4:], uint32(n))
	le.PutUint32(d[8:], uint32(2*n))
	le.PutUint16(d[12:], 1)
	le.PutUint16(d[14:], 32)
	px, mask := d[40:], d[40+n*n*4:]
	for y := 0; y < n; y++ {
		row := n - 1 - y // bottom up
		for x := 0; x < n; x++ {
			c := img.NRGBAAt(x, y)
			o := (row*n + x) * 4
			px[o], px[o+1], px[o+2], px[o+3] = c.B, c.G, c.R, c.A
			if c.A == 0 {
				mask[row*maskStride+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return out
}
