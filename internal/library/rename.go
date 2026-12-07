package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/chain"
)

// FileName is a game title as a file name, without extension: ": "
// becomes " - " (a subtitle), the characters Windows forbids go, and
// leading and trailing dots and spaces too. "Witchaven II: Blood
// Vengeance" is "Witchaven II - Blood Vengeance".
func FileName(title string) string {
	s := strings.ReplaceAll(title, ": ", " - ")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' ' // collapsed below: "AC/DC" is "AC DC"
		}
		return r
	}, s)
	return strings.Trim(strings.Join(strings.Fields(s), " "), ". ")
}

// DSaves are the D: saves of archive in saveDir, by file name: an OS
// image game's <name>-<HASH>.sav (dSave), a differencing disk over a disk
// built from the archive's files, which no longer applies once they
// change (a repack's new DOSZ.TOML is enough).
func DSaves(archive, saveDir string) []string {
	stem := strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
	es, _ := os.ReadDir(saveDir)
	var out []string
	for _, e := range es {
		if m := dSave.FindStringSubmatch(e.Name()); m != nil && m[1] == stem {
			out = append(out, e.Name())
		}
	}
	return out
}

// RenameArchive renames archive after title (FileName, in its folder)
// with the saves that follow its name and stay valid - <name>.pure.zip
// (C: changes, by DOS path) and <name>-CDRIVE.sav (an OS image's C:) in
// saveDir - and its play statistics (stats, if not nil). A D: save
// (DSaves) is left: it applies to the archive's old files only. It
// refuses when another archive beside it names it as its parent, or the
// new name is taken. It returns the new path and the saves it renamed.
func RenameArchive(archive, title, saveDir string, stats *Stats) (string, []string, error) {
	dir, ext := filepath.Dir(archive), filepath.Ext(archive)
	stem := strings.TrimSuffix(filepath.Base(archive), ext)
	newStem := FileName(title)
	if newStem == "" || newStem == stem {
		return archive, nil, nil
	}
	if users := chain.UsedBy(dir, archive); len(users) > 0 {
		return archive, nil, fmt.Errorf("%s is the parent of %d archive(s), which name it by its file name", filepath.Base(archive), len(users))
	}
	renamed := filepath.Join(dir, newStem+ext)
	if _, err := os.Stat(renamed); err == nil {
		return archive, nil, fmt.Errorf("%s already exists", filepath.Base(renamed))
	}
	if err := os.Rename(archive, renamed); err != nil {
		return archive, nil, err
	}
	var moved []string
	if saveDir != "" {
		for _, suffix := range []string{".pure.zip", "-CDRIVE.sav"} {
			from, to := filepath.Join(saveDir, stem+suffix), filepath.Join(saveDir, newStem+suffix)
			if _, err := os.Stat(from); err != nil {
				continue
			}
			if _, err := os.Stat(to); err == nil {
				continue // never over another game's save
			}
			if err := os.Rename(from, to); err == nil {
				moved = append(moved, newStem+suffix)
			}
		}
		// The game's save folder, "<name> [<hash>]", takes the new name; it
		// is found by the hash, so a failure costs only the label.
		if base := filepath.Base(saveDir); strings.HasPrefix(base, stem+" [") {
			to := filepath.Join(filepath.Dir(saveDir), newStem+strings.TrimPrefix(base, stem))
			if _, err := os.Stat(to); err != nil {
				os.Rename(saveDir, to)
			}
		}
	}
	if stats != nil {
		stats.Rename(archive, renamed)
	}
	return renamed, moved, nil
}
