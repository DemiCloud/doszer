// Package export copies archives into a frontend's folders, or the same
// layout into a ZIP, with what they need: a game into its ROM folder
// (its system's subfolder, for a layout with one), its parents beside it
// (DOSBox Pure looks for a parent in the archive's own directory:
// src/dos/drive_zip.cpp, zipDriveImpl), and the shell or OS image it
// boots into the BIOS folder, DOSBox Pure's system directory, at the
// path AUTOBOOT.DBP names (dosbox_pure_run.h, ReadAutoBoot). Where those
// folders are is a Layout's: RetroDECK's is one of them.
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
	"github.com/DemiCloud/doszer/internal/zipw"
)

// A Layout is where a frontend (or a plain folder) keeps games under a
// root folder: the ROM folder, with a subfolder per system or none, the
// BIOS folder (DOSBox Pure's system directory) and the saves folder.
// Supporting another frontend is adding its Layout to Layouts.
type Layout struct {
	Name, Label       string            // export --to's name; the window's
	ROMs, BIOS, Saves string            // folders under the root
	Systems           map[string]string // install.Systems to a subfolder of ROMs; nil: every game in ROMs itself
	find              func() (Target, bool)
}

// Layouts are the layouts export writes, the first the window's default.
var Layouts = []Layout{
	{
		Name: "retrodeck", Label: "RetroDECK", ROMs: "roms", BIOS: "bios", Saves: "saves",
		// ES-DE's system folders for DOSBox Pure; RetroArch keeps saves
		// per ROM folder (sort by content directory), so saves/<system>.
		Systems: map[string]string{install.SystemDOS: "dos", install.SystemWin3x: "windows3x", install.SystemWin9x: "windows9x"},
		find:    findRetroDECK,
	},
	{Name: "plain", Label: "One folder", ROMs: "roms", BIOS: "bios", Saves: "saves"},
}

// LayoutNamed is the layout named name.
func LayoutNamed(name string) (Layout, error) {
	var names []string
	for _, l := range Layouts {
		if l.Name == name {
			return l, nil
		}
		names = append(names, l.Name)
	}
	return Layout{}, fmt.Errorf("--to %s: want %s", name, strings.Join(names, ", "))
}

// Target is where archives go: a layout's folders, resolved.
type Target struct {
	Layout     Layout
	ROMs, BIOS string
	Saves      string // "" if there is none
	From       string // where they came from: "--dir", or the frontend's settings
	zip        bool   // into a new ZIP: the folders are its own
}

// At is l's folders under root, whose ROM and BIOS folders must exist.
func (l Layout) At(root string) (Target, error) {
	t := Target{Layout: l, ROMs: filepath.Join(root, l.ROMs), BIOS: filepath.Join(root, l.BIOS), Saves: filepath.Join(root, l.Saves), From: "--dir"}
	if !isDir(t.ROMs) || !isDir(t.BIOS) {
		return Target{}, fmt.Errorf("%s: not a %s folder (no %s and %s folders)", root, l.Label, l.ROMs, l.BIOS)
	}
	return t, nil
}

// Find is l's folders as this machine's frontend's own settings name
// them; none for a layout without a frontend, or one not installed.
func (l Layout) Find() (Target, error) {
	if l.find != nil {
		if t, ok := l.find(); ok {
			t.Layout = l
			return t, nil
		}
	}
	return Target{}, fmt.Errorf("no %s folder found: give one with --dir", l.Label)
}

// Zip is l's folders in a new ZIP.
func (l Layout) Zip() Target {
	return Target{Layout: l, ROMs: l.ROMs, BIOS: l.BIOS, Saves: l.Saves, zip: true}
}

// romDir is the folder system's games go in.
func (t Target) romDir(system string) string {
	if t.Layout.Systems == nil {
		return t.ROMs
	}
	return filepath.Join(t.ROMs, t.Layout.Systems[system])
}

// saveDir is the folder system's games' saves go in: per ROM folder, as
// RetroArch keeps them.
func (t Target) saveDir(system string) string {
	if t.Layout.Systems == nil {
		return t.Saves
	}
	return filepath.Join(t.Saves, t.Layout.Systems[system])
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// Filter keeps the archives whose System is one of systems.
func Filter(archives, systems []string, systemDir string) []string {
	var out []string
	for _, a := range archives {
		for _, s := range systems {
			if System(chain.Resolve(a), systemDir) == s {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

// findRetroDECK finds RetroDECK's folders from its settings
// (retrodeck.json): its root's roms and bios, else its roms and bios
// folders.
func findRetroDECK() (Target, bool) {
	r := config.RetroDECK()
	if r.Home != "" && isDir(filepath.Join(r.Home, "roms")) && isDir(filepath.Join(r.Home, "bios")) {
		return Target{ROMs: filepath.Join(r.Home, "roms"), BIOS: filepath.Join(r.Home, "bios"), Saves: filepath.Join(r.Home, "saves"), From: config.FromRetroDECK}, true
	}
	if r.Usable() {
		return Target{ROMs: r.ROMs, BIOS: r.BIOS, Saves: r.Saves, From: config.FromRetroDECK}, true
	}
	return Target{}, false
}

// System is the system an archive runs on (install.Systems), from how it
// boots: DOS, a shell or an OS image, by what it declares it provides in
// systemDir, else by its name (install.SystemOfIn).
func System(c *chain.Chain, systemDir string) string {
	switch c.Kind {
	case chain.KindShell:
		return install.SystemOfIn(systemDir, c.Boot, "")
	case chain.KindOS:
		return install.SystemOfIn(systemDir, "", c.Boot)
	}
	return install.SystemDOS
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
		dir := t.romDir(System(c, systemDir))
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

// PlanSaves works out copying each archive's saves (library.GameSaves, in
// saveDirOf(archive)) into the target's saves folder for its system
// (Target.saveDir), where RetroArch looks for a game's saves.
// A save played there since may be newer: by modification time, a save
// missing there is copied, one older there replaced, one newer there kept
// (Newer). Parents have no saves of their own.
func PlanSaves(archives []string, systemDir string, t Target, saveDirOf func(archive string) string) []Step {
	var steps []Step
	for _, a := range archives {
		dir := saveDirOf(a)
		if dir == "" {
			continue
		}
		dst := t.saveDir(System(chain.Resolve(a), systemDir))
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
// in the target's ROM folders for systems (its ROM folder itself, for a
// layout without system folders) that steps don't export. Nothing else is touched: not the BIOS folder
// (shells, OS images), not saves, not other files (a frontend's). Only
// for a whole library: deleting what one export leaves out of a folder
// would remove the rest of it.
func Prune(steps []Step, t Target, systems []string) []Step {
	keep := map[string]bool{}
	for _, s := range steps {
		keep[strings.ToLower(filepath.Clean(s.To))] = true
	}
	var out []Step
	seen := map[string]bool{}
	for _, sys := range systems {
		dir := t.romDir(sys)
		if seen[dir] {
			continue
		}
		seen[dir] = true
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
