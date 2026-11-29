// Package export copies archives into a frontend's folders, with what
// they need: for RetroDECK, a game into roms/<system>/ (ES-DE's system
// folders for DOSBox Pure: dos, windows3x, windows9x), its parents
// beside it (DOSBox Pure looks for a parent in the archive's own
// directory: src/dos/drive_zip.cpp, zipDriveImpl), and the shell or OS
// image it boots into the BIOS folder, DOSBox Pure's system directory, at
// the path AUTOBOOT.DBP names (dosbox_pure_run.h, ReadAutoBoot). Or the
// same layout into a ZIP, to unpack into a RetroDECK folder.
package export

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/chain"
	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/library"
	"github.com/DemiCloud/doszer/internal/platform"
	"github.com/DemiCloud/doszer/internal/zipw"
)

// Target is where archives go: a ROM folder holding a folder per system,
// and the BIOS folder (DOSBox Pure's system directory).
type Target struct {
	ROMs, BIOS string
	Saves      string // RetroDECK's saves folder: a game's go in <Saves>/<system>, as RetroArch keeps them per ROM folder
	From       string // where they came from: "--dir", "RetroDECK", "system directory"
	Flat       bool   // every game in ROMs itself, no folder per system
	zip        bool   // into a new ZIP: ROMs and BIOS are its roms and bios
}

// Systems are the ES-DE system folders archives go in, by System.
var Systems = []string{"dos", "windows3x", "windows9x"}

// Filter keeps the archives whose System is one of systems.
func Filter(archives, systems []string) []string {
	var out []string
	for _, a := range archives {
		for _, s := range systems {
			if System(chain.Resolve(a)) == s {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

// FindRetroDECK finds RetroDECK's folders: dir's roms/ and bios/ if dir
// is given; else RetroDECK's settings (retrodeck.json: its root's, else
// its roms and bios folders); else RetroDECK's default root, retrodeck/
// in the home directory; else the parent of systemDir when it is a bios/
// beside a roms/ (a synced copy of RetroDECK's folder).
func FindRetroDECK(dir, systemDir string) (Target, error) {
	isDir := func(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
	root := func(dir, from string) (Target, bool) {
		t := Target{ROMs: filepath.Join(dir, "roms"), BIOS: filepath.Join(dir, "bios"), Saves: filepath.Join(dir, "saves"), From: from}
		return t, dir != "" && isDir(t.ROMs) && isDir(t.BIOS)
	}
	if dir != "" {
		if t, ok := root(dir, "--dir"); ok {
			return t, nil
		}
		return Target{}, fmt.Errorf("%s: not a RetroDECK folder (no roms and bios folders)", dir)
	}
	r := config.RetroDECK()
	if t, ok := root(r.Home, config.FromRetroDECK); ok {
		return t, nil
	}
	if r.ROMs != "" && r.BIOS != "" {
		return Target{ROMs: r.ROMs, BIOS: r.BIOS, Saves: r.Saves, From: config.FromRetroDECK}, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		if t, ok := root(filepath.Join(home, "retrodeck"), "~/retrodeck"); ok {
			return t, nil
		}
	}
	if systemDir != "" && strings.EqualFold(filepath.Base(systemDir), "bios") {
		if t, ok := root(filepath.Dir(systemDir), "system directory"); ok {
			return t, nil
		}
	}
	return Target{}, errors.New("no RetroDECK folder found: give one with --dir")
}

// System is the ES-DE system folder an archive goes in, from how it
// boots: DOS, a Windows 3.x shell, or an OS image (Windows 3.x or 9x,
// by its name; 9x when the name doesn't tell).
func System(c *chain.Chain) string {
	switch c.Kind {
	case chain.KindShell:
		if install.GuessOS(install.SystemFile{Name: c.Boot, Shell: true}).Platform == platform.Win32 {
			return "windows9x"
		}
		return "windows3x"
	case chain.KindOS:
		if install.GuessOS(install.SystemFile{Name: c.Boot}).Platform == platform.Win16 {
			return "windows3x"
		}
		return "windows9x"
	}
	return "dos"
}

// Kinds of step.
const (
	Copy     = "copy"     // not there yet
	Replace  = "replace"  // there, different: copied with overwrite
	Same     = "same"     // there, the same size and time
	Conflict = "conflict" // there, different, and kept
	Missing  = "missing"  // the source isn't here
	Newer    = "newer"    // a save there is newer than here: kept
	Delete   = "delete"   // there and not exported (Prune): removed
)

// Step is one file of an export.
type Step struct {
	What   string `json:"what" yaml:"what" toml:"what"` // game, parent, system
	From   string `json:"from" yaml:"from" toml:"from"`
	To     string `json:"to" yaml:"to" toml:"to"`
	Action string `json:"action" yaml:"action" toml:"action"`
}

// Plan works out the steps exporting archives takes: each archive, the
// parents its chain names, and its shell or OS image from systemDir.
// overwrite replaces archives that differ; a shell or OS image is never
// replaced, only copied when missing (the copy there may have been
// changed by playing, and is the frontend's).
func Plan(archives []string, systemDir string, t Target, overwrite bool) ([]Step, error) {
	var steps []Step
	var clash error
	seen := map[string]string{} // destination, lowercased: its source
	add := func(what, from, to string, replaceable bool) {
		key := strings.ToLower(to)
		if prev, ok := seen[key]; ok {
			if prev != from && clash == nil {
				clash = fmt.Errorf("%s and %s both go to %s", prev, from, filepath.ToSlash(to))
			}
			return
		}
		seen[key] = from
		s := Step{What: what, From: from, To: to, Action: Copy}
		src, err := os.Stat(from)
		dst, derr := os.Stat(to)
		if t.zip {
			s.To, derr = filepath.ToSlash(to), os.ErrNotExist // a new file: nothing there
		}
		switch {
		case err != nil:
			s.Action = Missing
		case derr != nil:
		case dst.Size() == src.Size() && sameTime(dst.ModTime(), src.ModTime()):
			s.Action = Same
		case overwrite && replaceable:
			s.Action = Replace
		default:
			s.Action = Conflict
		}
		steps = append(steps, s)
	}
	for _, a := range archives {
		c := chain.Resolve(a)
		dir := t.ROMs
		if !t.Flat {
			dir = filepath.Join(dir, System(c))
		}
		for i, l := range c.Links {
			what := "game"
			if i > 0 || strings.EqualFold(filepath.Ext(l.Path), ".dosp") {
				what = "parent"
			}
			add(what, l.Path, filepath.Join(dir, filepath.Base(l.Path)), true)
		}
		if c.Kind == chain.KindShell || c.Kind == chain.KindOS {
			c.Locate(systemDir)
			if c.System == "" {
				if there := *c; !t.zip { // not here, but there already?
					if there.Locate(t.BIOS); there.System != "" {
						if _, ok := seen[strings.ToLower(there.System)]; !ok {
							seen[strings.ToLower(there.System)] = there.System
							steps = append(steps, Step{What: "system", From: there.System, To: there.System, Action: Same})
						}
						continue
					}
				}
				add("system", filepath.Join(systemDir, filepath.FromSlash(c.Boot)), filepath.Join(t.BIOS, filepath.FromSlash(c.Boot)), false)
				continue
			}
			rel, err := filepath.Rel(systemDir, c.System)
			if err != nil {
				return nil, err
			}
			add("system", c.System, filepath.Join(t.BIOS, rel), false)
		}
	}
	return steps, clash
}

// Apply copies the steps that copy or replace, keeping each file's
// modification time (so a later Plan sees it the same). Each goes to a
// temporary file beside its destination first, renamed into place.
func Apply(steps []Step, progress func(Step)) error {
	for _, s := range steps {
		if s.Action != Copy && s.Action != Replace && s.Action != Delete {
			continue
		}
		if progress != nil {
			progress(s)
		}
		if s.Action == Delete {
			if err := os.Remove(s.To); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err := copyFile(s.From, s.To); err != nil {
			return err
		}
	}
	return nil
}

// PlanZip is Plan into a new ZIP: each step's To is its path in the
// archive, roms/<system>/... and bios/..., RetroDECK's layout; flat,
// every game in roms/ itself.
func PlanZip(archives []string, systemDir string, flat bool) ([]Step, error) {
	return Plan(archives, systemDir, ZipTarget(flat), false)
}

// ZipTarget is the target of an export into a ZIP: its roms/, bios/ and
// saves/ folders, RetroDECK's layout.
func ZipTarget(flat bool) Target {
	return Target{ROMs: "roms", BIOS: "bios", Saves: "saves", Flat: flat, zip: true}
}

// PlanSaves works out copying each archive's saves (library.GameSaves, in
// saveDirOf(archive)) into the target's <Saves>/<system> (or Saves itself
// when flat), where RetroArch looks for a game's saves under RetroDECK.
// A save played there since may be newer: by modification time, a save
// missing there is copied, one older there replaced, one newer there kept
// (Newer). Parents have no saves of their own.
func PlanSaves(archives []string, t Target, saveDirOf func(archive string) string) []Step {
	var steps []Step
	for _, a := range archives {
		dir := saveDirOf(a)
		if dir == "" {
			continue
		}
		dst := t.Saves
		if !t.Flat {
			dst = filepath.Join(dst, System(chain.Resolve(a)))
		}
		for _, name := range library.GameSaves(a, dir) {
			s := Step{What: "save", From: filepath.Join(dir, name), To: filepath.Join(dst, name), Action: Copy}
			if t.zip {
				s.To = filepath.ToSlash(s.To)
				steps = append(steps, s)
				continue
			}
			src, err := os.Stat(s.From)
			dstFI, derr := os.Stat(s.To)
			switch {
			case err != nil:
				s.Action = Missing
			case derr != nil:
			case dstFI.Size() == src.Size() && sameTime(dstFI.ModTime(), src.ModTime()):
				s.Action = Same
			case dstFI.ModTime().After(src.ModTime()):
				s.Action = Newer
			default:
				s.Action = Replace
			}
			steps = append(steps, s)
		}
	}
	return steps
}

// Prune works out what a sync deletes there: every archive (.dosz, .dosp)
// in the target's systems folders - roms/<system> for each of systems -
// that steps don't export. Nothing else is touched: not the BIOS folder
// (shells, OS images), not saves, not other files (a frontend's). Only
// for a whole library: deleting what one export leaves out of a folder
// would remove the rest of it.
func Prune(steps []Step, t Target, systems []string) []Step {
	keep := map[string]bool{}
	for _, s := range steps {
		keep[strings.ToLower(filepath.Clean(s.To))] = true
	}
	var out []Step
	for _, sys := range systems {
		dir := filepath.Join(t.ROMs, sys)
		es, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range es {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !e.Type().IsRegular() || ext != ".dosz" && ext != ".dosp" {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if keep[strings.ToLower(filepath.Clean(p))] {
				continue
			}
			what := "game"
			if ext == ".dosp" {
				what = "parent"
			}
			out = append(out, Step{What: what, To: p, Action: Delete})
		}
	}
	return out
}

// ZipName is the ZIP an export into dir writes: doszer <date>.zip, or
// doszer <date> (2).zip and so on past the ones there.
func ZipName(dir string, now time.Time) string {
	base := "doszer " + now.Format("2006-01-02")
	p := filepath.Join(dir, base+".zip")
	for n := 2; ; n++ {
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d).zip", base, n))
	}
}

// WriteZip writes the steps that copy into a new ZIP at path, each with
// its file's modification time. Archives and shells are ZIPs already
// and are stored; OS images are deflated. It goes to a temporary file
// beside path first, renamed into place, and never replaces a file.
func WriteZip(path string, steps []Step, progress func(Step)) (err error) {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: already there", path)
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".doszer-export-*.zip")
	if err != nil {
		return err
	}
	done := interrupt.Remove(tmp.Name())
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
		done()
	}()
	w := zipw.New(tmp)
	w.TempDir = dir
	for _, s := range steps {
		if s.Action != Copy {
			continue
		}
		if progress != nil {
			progress(s)
		}
		if err := addFile(w, s); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { // CreateTemp's is 0600
		return err
	}
	if _, err := os.Lstat(path); err == nil { // appeared meanwhile
		return fmt.Errorf("%s: already there", path)
	}
	return os.Rename(tmp.Name(), path)
}

func addFile(w *zipw.Writer, s Step) error {
	f, err := os.Open(s.From)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(s.From))
	store := ext == ".dosz" || ext == ".dosp" || ext == ".zip"
	// zipw writes a time's UTC fields (a build mustn't depend on the
	// time zone); unpacking reads them as local time, so give it the
	// local wall clock: an unpacked file keeps its time, and a later
	// export into that folder finds it the same (Plan's sameTime).
	m := fi.ModTime()
	m = time.Date(m.Year(), m.Month(), m.Day(), m.Hour(), m.Minute(), m.Second(), 0, time.UTC)
	if err := w.Add(s.To, f, store, m); err != nil {
		return fmt.Errorf("%s: %w", s.From, err)
	}
	return nil
}

// sameTime compares modification times to FAT's two seconds: an SD card
// or a synced copy may round them.
func sameTime(a, b time.Time) bool {
	d := a.Sub(b)
	return d < 2*time.Second && d > -2*time.Second
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	fi, err := src.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(to), ".doszer-export-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		return fmt.Errorf("%s: %w", to, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chtimes(tmp.Name(), fi.ModTime(), fi.ModTime()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), to)
}
