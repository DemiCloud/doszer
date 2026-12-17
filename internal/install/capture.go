package install

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/manifest"
)

// Captured returns the changes an unattended installation's result holds
// (specification §5.14): the files added or modified under dir that none
// of the trim patterns (layout.trim) removes.
func Captured(changes []Change, dir string, trim []string, more ...string) []Change {
	dirs := append([]string{dir}, more...)
	var out []Change
next:
	for _, c := range changes {
		if c.Kind == Deleted || !underAny(c.Path, dirs) {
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
	sums, err := Sums(src, changes)
	if err != nil {
		return "", err
	}
	return HashSums(sums), nil
}

// FileSum is one line of a result's hash: a file's upper-case path and the
// SHA-256 of its content.
type FileSum struct{ Path, Sum string }

// Sums returns changes' files with their content hashes.
func Sums(src fs.FS, changes []Change) ([]FileSum, error) {
	out := make([]FileSum, 0, len(changes))
	for _, c := range changes {
		f, err := src.Open(c.Path)
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Path, err)
		}
		out = append(out, FileSum{strings.ToUpper(c.Path), hex.EncodeToString(h.Sum(nil))})
	}
	return out, nil
}

// HashSums is the result's hash (§5.14) of sums, in any order.
func HashSums(sums []FileSum) string {
	sorted := append([]FileSum(nil), sums...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	all := sha256.New()
	for _, l := range sorted {
		fmt.Fprintf(all, "%s %s\n", l.Path, l.Sum)
	}
	return hex.EncodeToString(all.Sum(nil))
}

// ArchiveSums returns the files of the archive at path that a result's
// hash covers: those under dir that none of the trim patterns removes,
// leaving out DOSZ.TOML. It is what an installation that reproduces the
// archive's files must give (--expect-from).
func ArchiveSums(path, dir string, trim []string, more ...string) ([]FileSum, error) {
	dirs := append([]string{dir}, more...)
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var out []FileSum
next:
	for _, e := range zr.File {
		if strings.HasSuffix(e.Name, "/") || strings.EqualFold(e.Name, manifest.FileName) || !underAny(e.Name, dirs) {
			continue
		}
		for _, p := range trim {
			if build.MatchGlob(p, e.Name) {
				continue next
			}
		}
		rc, err := e.Open()
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		_, err = io.Copy(h, rc)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		out = append(out, FileSum{strings.ToUpper(e.Name), hex.EncodeToString(h.Sum(nil))})
	}
	return out, nil
}

// WithoutDerived returns want without the files an extraction adds after
// the result's hash is taken: the generated registry file and the DLLs
// copied from Windows' own folders (copyImportedDLLs). changes are the
// session's changes.
func WithoutDerived(want []FileSum, changes []Change) []FileSum {
	sys := map[string]bool{} // upper-case names of the DLLs the installer put in WINDOWS[/SYSTEM]
	for _, c := range changes {
		d := strings.ToUpper(path.Dir(c.Path))
		if c.Kind != Deleted && strings.EqualFold(path.Ext(c.Path), ".dll") && (d == "WINDOWS" || d == "WINDOWS/SYSTEM") {
			sys[strings.ToUpper(path.Base(c.Path))] = true
		}
	}
	var out []FileSum
	for _, f := range want {
		base := path.Base(f.Path)
		if base == RegistryFile || (strings.HasSuffix(base, ".DLL") && sys[base]) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// DiffSums describes how got differs from want: files only in one of them
// and files whose content differs. Empty when they are the same.
func DiffSums(want, got []FileSum) []string {
	w := map[string]string{}
	for _, f := range want {
		w[f.Path] = f.Sum
	}
	var out []string
	seen := map[string]bool{}
	for _, f := range got {
		seen[f.Path] = true
		switch s, ok := w[f.Path]; {
		case !ok:
			out = append(out, "+ "+f.Path+" (installed, not expected)")
		case s != f.Sum:
			out = append(out, "~ "+f.Path+" (content differs)")
		}
	}
	for _, f := range want {
		if !seen[f.Path] {
			out = append(out, "- "+f.Path+" (expected, not installed)")
		}
	}
	sort.Strings(out)
	return out
}
