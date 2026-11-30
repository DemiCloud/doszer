package dump

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/zipw"
)

// What an archive (.zip, .dosz, .dosp) holds, for Import.
const (
	ArchiveDisc   = "disc"   // one CUE sheet: a disc image, Import's
	ArchiveDoszer = "doszer" // a valid manifest at its root: repack it instead
	ArchiveFiles  = "files"  // a game's files, with no valid manifest: ImportArchive's
	ArchiveFloppy = "floppy" // nothing but floppy images: ImportFloppies'
)

// IsArchive reports whether p is named as an archive Import or
// ImportArchive reads.
func IsArchive(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".zip", ".dosz", ".dosp":
		return true
	}
	return false
}

// ArchiveKind says what an archive holds (Inspect's Kind).
func ArchiveKind(p string) (string, error) {
	st, err := Inspect(p)
	return st.Kind, err
}

// Status is what an archive holds and, when it has no valid manifest,
// why not.
type Status struct {
	Kind    string // ArchiveDisc, ArchiveDoszer or ArchiveFiles
	Problem string // "" for a valid manifest; else, e.g. "no manifest", "an old manifest (format 0)"
}

// Inspect says what an archive holds: a doszer archive (a DOSZ.TOML at
// its root that is a valid manifest of this format), a disc image
// (exactly one CUE sheet), floppy images and nothing else, or a game's
// files.
func Inspect(p string) (Status, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return Status{}, err
	}
	defer zr.Close()
	cues, floppies, files := 0, 0, 0
	problem := "no manifest"
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, "/") {
			files++
			if IsDiskImage(f.Name) {
				floppies++
			}
		}
		switch {
		case f.Name == manifest.FileName:
			problem = manifestProblem(f)
			if problem == "" {
				return Status{Kind: ArchiveDoszer}, nil
			}
		case strings.EqualFold(pathpkg.Ext(f.Name), ".cue"):
			cues++
		}
	}
	switch {
	case cues == 1:
		return Status{Kind: ArchiveDisc, Problem: problem}, nil
	case floppies > 0 && floppies == files:
		return Status{Kind: ArchiveFloppy, Problem: problem}, nil
	}
	return Status{Kind: ArchiveFiles, Problem: problem}, nil
}

// manifestProblem says why an archive's DOSZ.TOML isn't a valid
// manifest of this format, or "" if it is.
func manifestProblem(f *zip.File) string {
	rc, err := f.Open()
	if err != nil {
		return "a manifest that can't be read: " + err.Error()
	}
	data, err := io.ReadAll(io.LimitReader(rc, 16<<20))
	rc.Close()
	if err != nil {
		return "a manifest that can't be read: " + err.Error()
	}
	var head struct {
		Format int `toml:"format"`
	}
	if toml.Unmarshal(manifest.TrimBOM(data), &head) == nil {
		switch {
		case head.Format > 0 && head.Format < manifest.FormatVersion:
			return fmt.Sprintf("an old manifest (format %d; this doszer writes format %d)", head.Format, manifest.FormatVersion)
		case head.Format > manifest.FormatVersion:
			return fmt.Sprintf("a newer manifest (format %d; this doszer reads format %d)", head.Format, manifest.FormatVersion)
		}
	}
	if _, err := manifest.Parse(data, ""); err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		return "a manifest that isn't valid: " + first
	}
	return ""
}

// ImportArchive extracts a game's archive into dir, every file at its
// path with the date recorded for it (its MS-DOS date and time, the one
// DOSBox Pure reads), and returns how many files it wrote. A file already
// in dir is an error, as is an entry naming a path outside it, a name no
// file system holds, or two entries that would be one file (paths match
// case-insensitively) or a file where a folder is. Every check comes
// first; a write failing part-way removes what was written, so a failed
// import leaves dir as it was.
func ImportArchive(archive, dir string) (n int, err error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	type entry struct {
		f    *zip.File
		path string
	}
	var entries []entry
	files := map[string]string{} // upper-cased path: the entry's name
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if strings.HasSuffix(name, "/") {
			continue // a folder: made for the files in it
		}
		clean := pathpkg.Clean(name)
		if pathpkg.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || isDrivePath(clean) {
			return 0, fmt.Errorf("%s: entry %q is outside the archive's folder", archive, f.Name)
		}
		if strings.ContainsFunc(clean, func(r rune) bool { return r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) }) {
			return 0, fmt.Errorf("%s: entry %q: not a valid file name", archive, f.Name)
		}
		// A device name is a device to Windows before 11 and to DOS once
		// built into an archive; a trailing dot or space is dropped by
		// Windows, so the file would no longer match its entry.
		for _, c := range strings.Split(clean, "/") {
			switch {
			case manifest.IsDeviceName(c):
				return 0, fmt.Errorf("%s: entry %q: %s is a device name", archive, f.Name, c)
			case strings.HasSuffix(c, ".") || strings.HasSuffix(c, " "):
				return 0, fmt.Errorf("%s: entry %q: a name ending in a dot or space", archive, f.Name)
			}
		}
		key := strings.ToUpper(clean)
		if other, dup := files[key]; dup {
			if other == f.Name {
				return 0, fmt.Errorf("%s: entry %q appears twice", archive, f.Name)
			}
			return 0, fmt.Errorf("%s: entries %q and %q are one file (paths match case-insensitively)", archive, other, f.Name)
		}
		files[key] = f.Name
		entries = append(entries, entry{f, filepath.Join(dir, filepath.FromSlash(clean))})
	}
	if len(entries) == 0 {
		return 0, fmt.Errorf("%s: no files", archive)
	}
	for key, name := range files {
		for d := pathpkg.Dir(key); d != "." && d != "/"; d = pathpkg.Dir(d) {
			if other, ok := files[d]; ok {
				return 0, fmt.Errorf("%s: entry %q is a file, and %q is in a folder of that name", archive, other, name)
			}
		}
	}
	for _, e := range entries {
		if _, err := os.Stat(e.path); err == nil {
			return 0, fmt.Errorf("%s already exists", e.path)
		}
	}

	var written, made []string
	defer func() {
		if err == nil {
			return
		}
		for _, p := range written {
			os.Remove(p)
		}
		for i := len(made) - 1; i >= 0; i-- {
			os.Remove(made[i]) // only if empty
		}
	}()
	for _, e := range entries {
		if made, err = mkdirAll(filepath.Dir(e.path), made); err != nil {
			return n, err
		}
		rc, err := e.f.Open()
		if err != nil {
			return n, fmt.Errorf("%s: %w", e.f.Name, err)
		}
		err = writeNew(e.path, func(w io.Writer) error {
			_, err := io.Copy(w, rc)
			return err
		})
		rc.Close()
		if err != nil {
			return n, fmt.Errorf("%s: %w", e.f.Name, err)
		}
		written = append(written, e.path)
		// The recorded wall-clock time, as the files' own clock tells it.
		m := zipw.DOSModified(&e.f.FileHeader)
		local := time.Date(m.Year(), m.Month(), m.Day(), m.Hour(), m.Minute(), m.Second(), 0, time.Local)
		os.Chtimes(e.path, local, local)
		n++
	}
	return n, nil
}

// isDrivePath reports whether p starts with a drive: "C:" alone or
// "C:/...". "a:b.txt" is only a name no file system holds.
func isDrivePath(p string) bool {
	return len(p) >= 2 && p[1] == ':' && (len(p) == 2 || p[2] == '/')
}

// mkdirAll is os.MkdirAll, adding each folder it creates to made,
// outermost first.
func mkdirAll(dir string, made []string) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			break
		}
		missing = append(missing, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil && !os.IsExist(err) {
			return made, err
		}
		made = append(made, missing[i])
	}
	return made, nil
}

// ImportFloppies imports each floppy image in an archive of nothing else
// into dir, as ImportDisk imports one (its size and FAT checked, an .imd
// converted), in name order, under its own name.
func ImportFloppies(archive, dir string) ([]*DiskResult, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var files []*zip.File
	seen := map[string]string{}
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		base := pathpkg.Base(strings.ReplaceAll(f.Name, `\`, "/"))
		if base == "." || base == ".." || strings.ContainsFunc(base, func(r rune) bool { return r < 0x20 || strings.ContainsRune(`<>:"|?*`, r) }) || manifest.IsDeviceName(base) {
			return nil, fmt.Errorf("%s: entry %q: not a valid file name", archive, f.Name)
		}
		if other, dup := seen[strings.ToUpper(base)]; dup {
			return nil, fmt.Errorf("%s: entries %q and %q have one name", archive, other, f.Name)
		}
		seen[strings.ToUpper(base)] = f.Name
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	tmp, err := os.MkdirTemp("", "doszer-floppies-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	var out []*DiskResult
	for _, f := range files {
		// A floppy image is at most a few MB (ImportDisk refuses others).
		if f.UncompressedSize64 > maxIMDSize*8 {
			return out, fmt.Errorf("%s: %s: %d bytes is no floppy image", archive, f.Name, f.UncompressedSize64)
		}
		p := filepath.Join(tmp, pathpkg.Base(strings.ReplaceAll(f.Name, `\`, "/")))
		rc, err := f.Open()
		if err != nil {
			return out, fmt.Errorf("%s: %w", f.Name, err)
		}
		w, err := os.Create(p)
		if err == nil {
			_, err = io.Copy(w, io.LimitReader(rc, maxIMDSize*8+1))
			if cerr := w.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return out, fmt.Errorf("%s: %w", f.Name, err)
		}
		m := zipw.DOSModified(&f.FileHeader)
		local := time.Date(m.Year(), m.Month(), m.Day(), m.Hour(), m.Minute(), m.Second(), 0, time.Local)
		os.Chtimes(p, local, local)
		res, err := ImportDisk(p, dir)
		if err != nil {
			// Named by the archive's entry, not the temporary copy.
			return out, fmt.Errorf("%s: %s", archive, strings.ReplaceAll(err.Error(), tmp+string(filepath.Separator), ""))
		}
		out = append(out, res)
	}
	return out, nil
}

// ErrDoszerArchive is ImportArchive's caller's answer for an archive
// with a valid manifest: it is rebuilt as it is (repack), not imported.
var ErrDoszerArchive = errors.New("it has a valid manifest: repack it instead")
