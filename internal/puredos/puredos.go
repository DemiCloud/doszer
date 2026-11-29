// Package puredos identifies installed DOS games by the Pure DOS DAT
// (github.com/PureDOS/DAT): Logiqx datfiles whose games are DOSZ packages,
// each listing the files inside it - name (relative to C:, "/"), size,
// CRC-32, MD5, SHA-1. A game's archive matches when it holds every one of
// a game's files: same name (folders aside, so a game kept in C:\GAME
// still matches a set listed at the root), size and CRC-32, read from the
// archive's central directory without decompressing anything.
//
// The datfiles state no redistribution terms, so they are fetched at run
// time into the user cache, refreshed weekly, and never built in. Disc
// images in a set are CHD files, which doszer archives don't hold: disc
// games are Redump's to identify.
package puredos

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Files are the datfiles fetched: the main set, its variants, freeware,
// extras, mods and adult games.
var Files = []string{
	"PureDOSDAT.xml",
	"PureDOSDAT_Variants_Digital.xml",
	"PureDOSDAT_Variants_Install.xml",
	"PureDOSDAT_Variants_Language.xml",
	"PureDOSDAT_Variants_Misc.xml",
	"PureDOSDAT_Freeware.xml",
	"PureDOSDAT_Extra.xml",
	"PureDOSDAT_Mods.xml",
	"PureDOSDAT_Adult.xml",
}

// BaseURL is where Files are fetched from.
const BaseURL = "https://raw.githubusercontent.com/PureDOS/DAT/main/"

// RepoURL is the datfile's home, for links.
const RepoURL = "https://github.com/PureDOS/DAT"

// refreshAfter is how old the cache may get before Select fetches again.
const refreshAfter = 7 * 24 * time.Hour

// Game is one DOSZ package of the datfile.
type Game struct {
	Name        string `json:"name" yaml:"name" toml:"name"` // the package's name without .dosz: "Doom (1993) (id Software)"
	Description string `json:"description,omitempty" yaml:"description,omitempty" toml:"description,omitempty"`
	Year        string `json:"year,omitempty" yaml:"year,omitempty" toml:"year,omitempty"`
	Developer   string `json:"developer,omitempty" yaml:"developer,omitempty" toml:"developer,omitempty"`
	Files       []File `json:"-" yaml:"-" toml:"-"`
}

// File is one file of a Game.
type File struct {
	Name string // slash-separated, relative to C:
	Size int64
	CRC  uint32
}

// key is what a file is matched by: its base name (upper case), size and
// CRC-32.
type key struct {
	base string
	size int64
	crc  uint32
}

func keyOf(name string, size int64, crc uint32) key {
	return key{strings.ToUpper(path.Base(strings.ReplaceAll(name, `\`, "/"))), size, crc}
}

// DB is the loaded datfiles.
type DB struct {
	Games   []Game
	Version string // the main datfile's header version
	byFile  map[key][]int
}

// Entry is a file of an archive, as its central directory records it.
type Entry struct {
	Name string
	Size int64
	CRC  uint32
}

// Match returns the game whose every file the entries hold, the one with
// the most files if several do, or nil. Directories and empty files say
// nothing about a game and are skipped on both sides.
func (db *DB) Match(entries []Entry) *Game {
	if db == nil {
		return nil
	}
	have := map[key]int{}
	for _, e := range entries {
		if strings.HasSuffix(e.Name, "/") || e.Size == 0 {
			continue
		}
		have[keyOf(e.Name, e.Size, e.CRC)]++
	}
	seen := map[int]bool{}
	var best *Game
	for k := range have {
		for _, gi := range db.byFile[k] {
			if seen[gi] {
				continue
			}
			seen[gi] = true
			g := &db.Games[gi]
			need := map[key]int{}
			for _, f := range g.Files {
				if f.Size > 0 {
					need[keyOf(f.Name, f.Size, f.CRC)]++
				}
			}
			all := len(need) > 0
			for fk, n := range need {
				if have[fk] < n {
					all = false
					break
				}
			}
			if all && (best == nil || len(g.Files) > len(best.Files)) {
				best = g
			}
		}
	}
	return best
}

// Parse reads datfiles into one DB.
func Parse(readers ...io.Reader) (*DB, error) {
	db := &DB{byFile: map[key][]int{}}
	for _, r := range readers {
		var df struct {
			Header struct {
				Name    string `xml:"name"`
				Version string `xml:"version"`
			} `xml:"header"`
			Games []struct {
				Name        string `xml:"name,attr"`
				Description string `xml:"description"`
				Year        string `xml:"year"`
				Developer   string `xml:"developer"`
				Roms        []struct {
					Name string `xml:"name,attr"`
					Size string `xml:"size,attr"`
					CRC  string `xml:"crc,attr"`
				} `xml:"rom"`
			} `xml:"game"`
		}
		dec := xml.NewDecoder(r)
		dec.Strict = false // the DOCTYPE names an external DTD
		if err := dec.Decode(&df); err != nil {
			return nil, fmt.Errorf("Pure DOS DAT: %w", err)
		}
		if db.Version == "" && df.Header.Name == "Pure DOS DAT" {
			db.Version = df.Header.Version
		}
		for _, g := range df.Games {
			game := Game{Name: strings.TrimSuffix(g.Name, ".dosz"), Description: g.Description, Year: g.Year, Developer: g.Developer}
			for _, r := range g.Roms {
				size, err1 := strconv.ParseInt(r.Size, 10, 64)
				crc, err2 := strconv.ParseUint(r.CRC, 16, 32)
				if err1 != nil || err2 != nil {
					continue
				}
				game.Files = append(game.Files, File{r.Name, size, uint32(crc)})
			}
			if len(game.Files) == 0 {
				continue
			}
			gi := len(db.Games)
			db.Games = append(db.Games, game)
			for _, f := range game.Files {
				if f.Size > 0 {
					k := keyOf(f.Name, f.Size, f.CRC)
					db.byFile[k] = append(db.byFile[k], gi)
				}
			}
		}
	}
	return db, nil
}

// CacheDir is where the fetched datfiles are kept.
func CacheDir() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "doszer", "puredos"), nil
}

// Cached loads the cached datfiles without fetching, and when they were
// fetched; nil if there are none.
func Cached() (*DB, time.Time, error) {
	dir, err := CacheDir()
	if err != nil {
		return nil, time.Time{}, err
	}
	main := filepath.Join(dir, Files[0])
	fi, err := os.Stat(main)
	if err != nil {
		return nil, time.Time{}, nil
	}
	var readers []io.Reader
	for _, name := range Files {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue // a datfile that couldn't be fetched
		}
		defer f.Close()
		readers = append(readers, f)
	}
	db, err := Parse(readers...)
	return db, fi.ModTime(), err
}

// Update fetches every datfile into the cache. The main one must come;
// the others are kept from an earlier fetch if they don't.
func Update() error {
	dir, err := CacheDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 60 * time.Second}
	var errs []error
	for i, name := range Files {
		if err := fetch(client, BaseURL+name, filepath.Join(dir, name)); err != nil {
			if i == 0 {
				return err
			}
			errs = append(errs, err)
		}
	}
	now := time.Now()
	os.Chtimes(filepath.Join(dir, Files[0]), now, now) // the fetch's time, even if unchanged
	return errors.Join(errs...)
}

func fetch(client *http.Client, url, dst string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 64<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// Stale reports whether the cache is missing or older than a week.
func Stale() bool {
	dir, err := CacheDir()
	if err != nil {
		return true
	}
	fi, err := os.Stat(filepath.Join(dir, Files[0]))
	return err != nil || time.Since(fi.ModTime()) > refreshAfter
}

// Select returns the datfiles, fetching them first if the cache is stale
// and the network allows; with no cache and no network, nil and the
// fetch's error.
func Select() (*DB, error) {
	var fetchErr error
	if Stale() {
		fetchErr = Update()
	}
	db, _, err := Cached()
	if err != nil {
		return nil, err
	}
	if db == nil && fetchErr != nil {
		return nil, fetchErr
	}
	return db, nil
}

// DirEntries lists a source directory's files as Match takes them: name
// relative to dir, size and CRC-32, read from each file. Files larger
// than maxFile (a disc image) are left out: no set lists one.
func DirEntries(dir string, maxFile int64) ([]Entry, error) {
	var out []Entry
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil || fi.Size() == 0 || fi.Size() > maxFile {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := crc32.NewIEEE()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, Entry{Name: filepath.ToSlash(rel), Size: fi.Size(), CRC: h.Sum32()})
		return nil
	})
	return out, err
}

// Title is a set's game title: its description, else its name without
// the year, company and variant in parentheses.
func (g *Game) Title() string {
	if g.Description != "" {
		return g.Description
	}
	if i := strings.Index(g.Name, " ("); i > 0 {
		return g.Name[:i]
	}
	return g.Name
}

// DOSCURL is where a set's DOSC file is: the overlay of config files,
// patches and launch settings Pure DOS DAT ships beside its DOSZ.
func DOSCURL(name string) string {
	return BaseURL + "dosc/" + strings.ReplaceAll(url.PathEscape(name+".dosc"), "+", "%2B")
}

// FetchDOSC returns a set's DOSC file, from the cache or fetched into it;
// nil and no error if the set has none.
func FetchDOSC(name string) ([]byte, error) {
	dir, err := CacheDir()
	if err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "dosc", name+".dosc")
	if data, err := os.ReadFile(p); err == nil {
		return data, nil
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Get(DOSCURL(name))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", DOSCURL(name), resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
		os.WriteFile(p, data, 0o644)
	}
	return data, nil
}

// DOSCSettings returns a DOSC file's root DOS.YML settings, key to value,
// in file order: the settings every launch of the game uses (a
// [variant]/ directory's are a launch configuration's).
func DOSCSettings(dosc []byte) ([][2]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(dosc), int64(len(dosc)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "DOS.YML") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		if err != nil {
			return nil, err
		}
		var out [][2]string
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
			if strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			if i := strings.Index(v, " #"); i >= 0 {
				v = v[:i]
			}
			if k, v = strings.TrimSpace(k), strings.TrimSpace(v); k != "" && v != "" {
				out = append(out, [2]string{k, v})
			}
		}
		return out, nil
	}
	return nil, nil
}
