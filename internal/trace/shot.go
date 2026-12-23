package trace

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// maxShots is how many entries Cork's CORK.SHT takes.
const maxShots = 8

// ParseShots normalises a --shot list (present numbers and e, separated by
// commas or spaces) to CORK.SHT's content; "" means no shots.
func ParseShots(list string) (string, error) {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if strings.EqualFold(t, "e") {
			t = "e"
		} else {
			n, err := strconv.Atoi(t)
			if err != nil || n < 1 || n > 9999 {
				return "", fmt.Errorf("--shot: %q is not a present number (1-9999) or e", t)
			}
			t = strconv.Itoa(n)
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) > maxShots {
		return "", fmt.Errorf("--shot: at most %d entries", maxShots)
	}
	return strings.Join(out, " "), nil
}

// maxInput is the largest --input file; Cork reads at most 64 KiB of it.
const maxInput = 64 << 10

// ReadInput reads a --input scripted-mouse file; "" means none (nil).
func ReadInput(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("--input: %w", err)
	}
	if len(b) > maxInput {
		return nil, fmt.Errorf("--input: %s is larger than %d KiB", path, maxInput>>10)
	}
	return b, nil
}

var shotName = regexp.MustCompile(`(?i)^SHOT(\d{4}|END)\.PPM$`)

// WriteShots converts the SHOT*.PPM files the game left in the saved C:
// drive for archive name to shot-NNNN.png and shot-end.png in dir, and
// returns the paths written.
func WriteShots(saveDir, name, dir string) ([]string, error) {
	var found string
	filepath.WalkDir(saveDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == name+".pure.zip" {
			found = p
		}
		return nil
	})
	if found == "" {
		return nil, errors.New("no saved C: drive to read the shots from")
	}
	zr, err := zip.OpenReader(found)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var out []string
	for _, f := range zr.File {
		m := shotName.FindStringSubmatch(filepath.Base(f.Name))
		if m == nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return out, err
		}
		img, err := DecodePPM(rc)
		rc.Close()
		if err != nil {
			return out, fmt.Errorf("%s: %w", f.Name, err)
		}
		p := filepath.Join(dir, "shot-"+strings.ToLower(m[1])+".png")
		if err := writePNG(p, img); err != nil {
			return out, err
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("the game left no shots (too few frames presented?)")
	}
	return out, nil
}

func writePNG(p string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		os.Remove(p)
		return err
	}
	return f.Close()
}

// DecodePPM reads a binary PPM (P6, maxval 255).
func DecodePPM(r io.Reader) (*image.RGBA, error) {
	br := bufio.NewReader(r)
	var magic string
	var w, h, max int
	if _, err := fmt.Fscan(br, &magic, &w, &h, &max); err != nil {
		return nil, fmt.Errorf("bad PPM header: %w", err)
	}
	if magic != "P6" || max != 255 || w < 1 || h < 1 || w > 4096 || h > 4096 {
		return nil, errors.New("not a P6 255 PPM of sane size")
	}
	if _, err := br.ReadByte(); err != nil { // the single whitespace after maxval
		return nil, err
	}
	pix := make([]byte, w*h*3)
	if _, err := io.ReadFull(br, pix); err != nil {
		return nil, fmt.Errorf("short PPM: %w", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		copy(img.Pix[i*4:], pix[i*3:i*3+3])
		img.Pix[i*4+3] = 255
	}
	return img, nil
}
