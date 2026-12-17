// Package install implements `doszer install`: it runs an installer under
// DOSBox Pure, the core embedded in doszer, against a temporary copy of a
// source, then extracts what the installer wrote from DOSBox Pure's save
// files (wiki "Install"). It also runs a built archive (Play).
package install

import (
	"fmt"
	"hash/crc32"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/info"
	"github.com/DemiCloud/doszer/internal/libretro"
	"github.com/DemiCloud/doszer/internal/platform"
	"github.com/DemiCloud/doszer/internal/runtime"
)

// Env is where DOSBox Pure finds OS images and shells, and keeps saves.
type Env struct {
	SystemDir string // "" when none is configured or found
	SaveDir   string
	Temporary bool   // SaveDir is removed after the session (Play, not set up)
	ShotDir   string // an unattended session saves a screenshot here every 2 s of emulated time
}

// Discover settles DOSBox Pure's directories. A given directory must
// exist. Otherwise the system directory is the first that exists of a
// system/ folder in the working directory, one beside the doszer
// executable and RetroDECK's BIOS folder (config.FindSystemDir); the save
// directory is doszer's
// own, in the user cache directory (Play searches further first:
// SaveBase).
func Discover(systemDir, saveDir string) (Env, error) {
	for _, d := range []string{systemDir, saveDir} {
		if d == "" {
			continue
		}
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			return Env{}, fmt.Errorf("%s: not a directory", d)
		}
	}
	e := Env{SystemDir: systemDir, SaveDir: saveDir}
	if e.SystemDir == "" {
		e.SystemDir = config.FindSystemDir().Path
	}
	if e.SaveDir == "" {
		var err error
		if e.SaveDir, err = config.CacheSaveDir(); err != nil {
			return Env{}, err
		}
		if err := os.MkdirAll(e.SaveDir, 0o755); err != nil {
			return Env{}, err
		}
	}
	return e, nil
}

// GameSaveDir is the folder Play keeps archive's saves in, without
// creating it: the save directory (configured - paths.saves or
// --save-dir -, else a saves/ folder, else doszer's cache) holds one
// folder per game, SaveFolder. RetroDECK's folder is the exception:
// RetroArch keeps its own saves flat in it, so doszer does too.
func GameSaveDir(archive, configured string) (string, error) {
	base, flat, err := SaveBase(archive, configured)
	if err != nil {
		return "", err
	}
	if base == "" {
		if base, err = config.CacheSaveDir(); err != nil {
			return "", err
		}
	}
	if flat {
		return base, nil
	}
	return SaveFolder(archive, base)
}

// SaveBase is the save directory configured, else a saves/ folder, else
// RetroDECK's for archive (flat: saves go in no folder of their own),
// else "".
func SaveBase(archive, configured string) (dir string, flat bool, err error) {
	if configured != "" {
		return configured, false, nil
	}
	if d := config.FindSaveDir(); d.Path != "" {
		return d.Path, false, nil
	}
	d, err := retroDeckSaveDir(archive)
	return d, d != "", err
}

// SaveFolder is archive's folder in the save directory base:
// "<name> [<first 12 hex digits of the content hash>]". It is found by
// the bracketed hash, so a folder named for the archive before a rename
// is still its folder; the name is for people. The content hash
// (info.ContentHash) covers the files without DOSZ.TOML: a manifest edit
// keeps the folder, a change to the files starts a new one, whose saves
// the old ones would not fit. Not created.
func SaveFolder(archive, base string) (string, error) {
	h, err := info.ContentHash(archive)
	if err != nil {
		return "", err
	}
	tag := " [" + h[:12] + "]"
	if es, err := os.ReadDir(base); err == nil {
		for _, e := range es {
			if e.IsDir() && strings.HasSuffix(e.Name(), tag) {
				return filepath.Join(base, e.Name()), nil
			}
		}
	}
	stem := strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
	return filepath.Join(base, stem+tag), nil
}

// PlaySaveDirNoCreate is the save directory found for archive when none
// is given: the first that exists of a saves/ folder in the working
// directory and one beside the doszer executable (as for system/), else,
// for an archive in RetroDECK's ROM folders, the folder RetroDECK's
// RetroArch keeps its saves in: <saves_path>/<the archive's folder name>
// (RetroArch's "sort saves by content directory", so roms/dos and
// roms/windows9x each get their own). Else "". install doesn't search:
// its sessions' throwaway saves stay in doszer's cache.
func PlaySaveDirNoCreate(archive string) (string, error) {
	if d := config.FindSaveDir(); d.Path != "" {
		return d.Path, nil
	}
	return retroDeckSaveDir(archive)
}

// retroDeckSaveDir is the folder RetroDECK's RetroArch keeps archive's
// saves in, "" when archive is not in its ROM folders.
func retroDeckSaveDir(archive string) (string, error) {
	rd := config.RetroDECK()
	if rd.ROMs == "" || rd.Saves == "" {
		return "", nil
	}
	abs, err := filepath.Abs(archive)
	if err != nil {
		return "", err
	}
	if !within(abs, rd.ROMs) {
		return "", nil // a test build, say: not RetroDECK's to keep
	}
	return filepath.Join(rd.Saves, filepath.Base(filepath.Dir(abs))), nil
}

// within reports whether p is inside dir, following symbolic links (a
// Steam Deck's ROM folder is often a link to an SD card).
func within(p, dir string) bool {
	resolve := func(s string) string {
		if r, err := filepath.EvalSymlinks(s); err == nil {
			return r
		}
		return s
	}
	rel, err := filepath.Rel(resolve(dir), resolve(p))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// launch runs a session's content in DOSBox Pure and returns when it
// closes. A variable so tests can stand in for DOSBox Pure.
var launch = runBuiltin

// runBuiltin runs the session in doszer's own window with the embedded
// core, which takes its directories and core options from doszer directly
// (internal/libretro).
func runBuiltin(e Env, s *Session) error {
	core, sdlLibs, err := builtin.Extract()
	if err != nil {
		return err
	}
	systemDir := e.SystemDir
	if systemDir == "" {
		systemDir = s.Dir // nothing to boot from: any directory will do
	}
	var dropped *string
	if s.AllowDrop {
		dropped = &s.Dropped
	}
	cfg := libretro.Config{
		Core:        core,
		SDL:         sdlLibs,
		Content:     s.Content,
		SystemDir:   systemDir,
		SaveDir:     e.SaveDir,
		Options:     s.CoreOptions,
		Title:       s.Title,
		System:      s.System,
		Dropped:     dropped,
		State:       s.State,
		Script:      s.Script,
		EndOnScript: s.EndOnInput,
	}
	closed := false
	var lastShot uint32
	if s.Timeout > 0 {
		cfg.Hidden = true
		cfg.Frames = math.MaxInt32 // unpaced; Timeout limits it
		cfg.Timeout = s.Timeout
		cfg.Closed = &closed
		if e.ShotDir != "" {
			if err := os.MkdirAll(e.ShotDir, 0o755); err != nil {
				return err
			}
			cfg.ScreenshotDir = e.ShotDir
			cfg.OnFrame = func(frame int, pix []byte, w, h, pitch int) {
				if frame%30 != 0 {
					return
				}
				sum := crc32.ChecksumIEEE(pix)
				if sum == lastShot {
					return // the screen hasn't changed
				}
				lastShot = sum
				{
					libretro.WriteFramePNG(filepath.Join(e.ShotDir, fmt.Sprintf("%06d.png", frame)), pix, w, h, pitch)
				}
			}
		}
	}
	if err := libretro.Run(cfg); err != nil {
		return err
	}
	if s.Timeout > 0 && !closed {
		return fmt.Errorf("the installer didn't finish within %v (install.timeout)", s.Timeout)
	}
	return nil
}

// Well-known names of a Windows 3.x shell and a Windows 9x image, in the
// order FindSystemFile tries them (wiki "Boot models").
var (
	ShellNames = []string{"Windows 3.1", "Windows 3.11", "Win31", "Win311", "WFW311"}
	Win98Names = []string{"Windows 98 (games)", "Windows 98", "Win98", "Windows 98 SE", "Win98SE"}
	Win95Names = append(append([]string{}, Win98Names...), "Windows 95 (games)", "Windows 95", "Win95")
)

// SystemFile is a shell or OS image DOSBox Pure finds in a system
// directory.
type SystemFile struct {
	Name  string // relative to the system directory, slash-separated, without extension: as boot.shell and boot.os take it
	File  string // the same with its extension
	Shell bool   // a .dosz shell, else an OS image
	Size  int64

	// Runtime is what the file declares it provides (specification §13);
	// nil when it has no runtime manifest, or an invalid one.
	Runtime *runtime.Runtime
}

// SystemFiles lists the shells and OS images in systemDir as DOSBox Pure
// counts them (dosbox_pure_libretro.cpp, DBP_ScanSystem): a shell is a
// .dosz, an image an .img, .ima or .vhd of at least 7 MB in whole
// 512-byte sectors, at any depth. Sorted by name.
func SystemFiles(systemDir string) []SystemFile {
	if systemDir == "" {
		return nil
	}
	var out []SystemFile
	filepath.WalkDir(systemDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		shell := ext == ".dosz"
		if !shell && !(ext == ".img" || ext == ".ima" || ext == ".vhd") {
			return nil
		}
		if !shell && (info.Size() < 7<<20 || info.Size()%512 != 0) {
			return nil
		}
		rel, err := filepath.Rel(systemDir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		f := SystemFile{Name: strings.TrimSuffix(rel, path.Ext(rel)), File: rel, Shell: shell, Size: info.Size()}
		f.Runtime, _ = runtime.Read(p, shell)
		out = append(out, f)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// FindSystemFile returns the first of names that names a shell (shell
// set) or an OS image in systemDir (SystemFiles), as a path relative to
// it without extension (as boot.shell and boot.os take it), or "". Names
// match case-insensitively, the shallowest file first.
func FindSystemFile(systemDir string, shell bool, names []string) string {
	found := map[string]string{} // lower-case base name without extension -> path
	depth := map[string]int{}
	for _, f := range SystemFiles(systemDir) {
		if f.Shell != shell {
			continue
		}
		k := strings.ToLower(path.Base(f.Name))
		if old, ok := depth[k]; !ok || strings.Count(f.Name, "/") < old {
			found[k], depth[k] = f.Name, strings.Count(f.Name, "/")
		}
	}
	for _, n := range names {
		if p, ok := found[strings.ToLower(n)]; ok {
			return p
		}
	}
	return ""
}

// osName reads the Windows version in a shell's or OS image's name.
var osName = regexp.MustCompile(`(?i)(?:^|[^0-9])(3\.?11|3\.?1|3\.?0|95|98|me)(?:[^0-9]|$)`)

// GuessOS reads what a shell or OS image is from its name, as init's name
// lists do (ShellNames, Win95Names, Win98Names): "Windows 98 (games)" is
// Windows 98, "WFW311" Windows 3.11. A shell is Windows 3.x unless its
// name says otherwise. NotProgram when the name doesn't tell.
func GuessOS(f SystemFile) platform.Target {
	base := path.Base(f.Name)
	m := osName.FindStringSubmatch(base)
	if m == nil {
		return platform.Target{}
	}
	switch v := strings.ToLower(strings.ReplaceAll(m[1], ".", "")); v {
	case "95":
		return platform.Target{Platform: platform.Win32, Major: 4, Minor: 0}
	case "98":
		return platform.Target{Platform: platform.Win32, Major: 4, Minor: 10}
	case "me":
		return platform.Target{Platform: platform.Win32, Major: 4, Minor: 90}
	case "30":
		return platform.Target{Platform: platform.Win16, Major: 3, Minor: 0}
	default: // 31, 311
		return platform.Target{Platform: platform.Win16, Major: 3, Minor: 10}
	}
}

// Provided is the Windows the file provides: what its runtime manifest
// declares (the newest), else what its name says (GuessOS).
func (f SystemFile) Provided() platform.Target {
	if f.Runtime != nil {
		if h := f.Runtime.Highest(); h.Platform != platform.NotProgram {
			return h
		}
	}
	return GuessOS(f)
}

// Runs reports whether the file runs programs that need need: by its
// runtime manifest when it has one (a declared list is the whole truth),
// else by its name (GuessOS, Satisfies), where a name that doesn't tell
// runs anything.
func (f SystemFile) Runs(need platform.Target) bool {
	if f.Runtime != nil {
		return f.Runtime.Meets(need)
	}
	have := GuessOS(f)
	return have.Platform == platform.NotProgram || Satisfies(have, need)
}

// Satisfies reports whether a system that is have runs programs that need
// need: Windows 9x runs Windows 3.x programs, a newer Windows an older
// one's, and every Windows DOS programs.
func Satisfies(have, need platform.Target) bool {
	switch {
	case need.Platform == platform.DOS || need.Platform == platform.NotProgram:
		return true
	case have.Platform == platform.Win32 && need.Platform == platform.Win16:
		return true
	case have.Platform != need.Platform:
		return false
	}
	return !have.Less(need)
}
