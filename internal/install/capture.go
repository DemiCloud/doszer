package install

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/build"
)

// Captured returns the changes an unattended installation's result holds
// (specification §5.14): the files added or modified under dir that none
// of the trim patterns (layout.trim) removes.
func Captured(changes []Change, dir string, trim []string) []Change {
	var out []Change
next:
	for _, c := range changes {
		if c.Kind == Deleted || !under(c.Path, dir) {
			continue
		}
		for _, p := range trim {
			if build.MatchGlob(p, c.Path) {
				continue next
			}
		}
		out = append(out, c)
	}
	return out
}

// CaptureHash is the result's hash (specification §5.14): the SHA-256 of
// one line per file, "<PATH> <SHA-256 of the content>\n", paths in upper
// case and sorted bytewise. Dates, times and sizes are not in it.
func CaptureHash(src fs.FS, changes []Change) (string, error) {
	type line struct{ path, sum string }
	lines := make([]line, 0, len(changes))
	for _, c := range changes {
		f, err := src.Open(c.Path)
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", fmt.Errorf("%s: %w", c.Path, err)
		}
		lines = append(lines, line{strings.ToUpper(c.Path), hex.EncodeToString(h.Sum(nil))})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].path < lines[j].path })
	all := sha256.New()
	for _, l := range lines {
		fmt.Fprintf(all, "%s %s\n", l.path, l.sum)
	}
	return hex.EncodeToString(all.Sum(nil)), nil
}
