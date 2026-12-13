package libretro

import (
	"fmt"
	"image"
	"strings"
	"testing"
)

// shotStats summarizes a screenshot as text, so a run can be judged
// without viewing the image: size, how much of it is lit, how many
// distinct colours, what changed since the previous shot (count and
// bounding box), and a coarse brightness map.
func shotStats(frame int, img, prev *image.NRGBA) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	colours := map[[3]byte]struct{}{}
	lit, changed := 0, 0
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := y*img.Stride + x*4
			c := [3]byte{img.Pix[o], img.Pix[o+1], img.Pix[o+2]}
			if len(colours) < 4096 {
				colours[c] = struct{}{}
			}
			if c != [3]byte{} {
				lit++
			}
			if prev != nil && prev.Bounds() == b {
				if string(prev.Pix[o:o+3]) != string(img.Pix[o:o+3]) {
					changed++
					minX, maxX = min(minX, x), max(maxX, x)
					minY, maxY = min(minY, y), max(maxY, y)
				}
			}
		}
	}
	var s strings.Builder
	fmt.Fprintf(&s, "frame %d %dx%d lit %d%% colours %d", frame, w, h, 100*lit/(w*h), len(colours))
	switch {
	case prev == nil || prev.Bounds() != b:
		s.WriteString(" first")
	case changed == 0:
		s.WriteString(" same")
	default:
		fmt.Fprintf(&s, " changed %d px in %d,%d-%d,%d", changed, minX, minY, maxX, maxY)
	}
	s.WriteString("\n")
	const cols, rows = 64, 16
	const ramp = " .:-=+*#%@"
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			x0, x1, y0, y1 := c*w/cols, (c+1)*w/cols, r*h/rows, (r+1)*h/rows
			sum, n := 0, 0
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					o := y*img.Stride + x*4
					sum += (int(img.Pix[o])*3 + int(img.Pix[o+1])*6 + int(img.Pix[o+2])) / 10
					n++
				}
			}
			s.WriteByte(ramp[sum/max(n, 1)*(len(ramp)-1)/255])
		}
		s.WriteString("\n")
	}
	return s.String()
}

func TestShotStats(t *testing.T) {
	a := image.NewNRGBA(image.Rect(0, 0, 64, 16))
	if got := shotStats(1, a, nil); !strings.Contains(got, "lit 0% colours 1 first") {
		t.Errorf("blank: %q", got)
	}
	b := image.NewNRGBA(a.Bounds())
	copy(b.Pix, a.Pix)
	if got := shotStats(2, b, a); !strings.Contains(got, " same") {
		t.Errorf("same: %q", got)
	}
	b.Pix[(3*64+5)*4] = 255
	got := shotStats(3, b, a)
	if !strings.Contains(got, "changed 1 px in 5,3-5,3") || !strings.Contains(got, "lit 0%") {
		t.Errorf("diff: %q", got)
	}
}
