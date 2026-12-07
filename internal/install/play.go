package install

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/manifest"
	dosruntime "github.com/DemiCloud/doszer/internal/runtime"
	"github.com/DemiCloud/doszer/internal/zipw"
)

// Play runs archive in DOSBox Pure and returns when its window closes.
// Its saves are named after it, in its own folder ("<name> [<hash>]",
// SaveFolder) under saveDir, else the found save directory (SaveBase;
// RetroDECK's stays flat), so a later Play of the same archive continues from them -
// unless doszer isn't set up (config.Configured), when they go to a
// temporary folder, removed after the session. An archive that
// boots an OS image runs it under "Discard" (playOptions): the image is
// never written to, and C: starts from it every time. options are more
// DOSBox Pure core options, by key with or without its dosbox_pure_
// prefix; specification §12's (playOptions) can't be changed.
//
// fresh plays it from a clean slate: the saves go in a temporary folder
// whatever the configuration, so the session starts as a new player's
// would (a test of the archive as built) and leaves the kept saves alone.
func Play(archive, systemDir, saveDir string, fresh bool, options map[string]string, state string) (Env, error) {
	coreOpts, err := sessionOptions(options)
	if err != nil {
		return Env{}, err
	}
	abs, err := filepath.Abs(archive)
	if err != nil {
		return Env{}, err
	}
	name := strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	boot, title, static, err := readArchive(abs, name)
	if err != nil {
		return Env{}, err
	}
	if fresh {
		saveDir = ""
	} else if saveDir, err = playSaves(abs, saveDir); err != nil {
		return Env{}, err
	}
	// Not set up, doszer keeps nothing: the saves live in a temporary
	// folder for the session. Nor does a fresh session.
	temp := false
	if saveDir == "" && (fresh || !config.Configured()) {
		if saveDir, err = os.MkdirTemp("", "doszer-saves-"); err != nil {
			return Env{}, err
		}
		temp = true
		done := interrupt.Remove(saveDir)
		defer func() {
			os.RemoveAll(saveDir)
			done()
		}()
	}
	env, err := Discover(systemDir, saveDir)
	env.Temporary = temp
	if err != nil {
		return Env{}, err
	}
	if kind, p, ok := strings.Cut(boot, "*"); ok && (kind == "O" || kind == "S") {
		if env.SystemDir == "" {
			return env, fmt.Errorf("%s boots %s from the system directory, and none is configured or found (set paths.system or pass --system-dir)", filepath.Base(archive), p)
		}
		if kind == "O" {
			if _, err := osImagePath(env.SystemDir, p); err != nil {
				return env, err
			}
		}
	}

	dir, err := os.MkdirTemp("", "doszer-run-")
	if err != nil {
		return env, err
	}
	s := &Session{
		unregister:  interrupt.Remove(dir),
		Name:        name,
		Content:     abs,
		Dir:         dir,
		Title:       "Doszer (" + title + ")",
		System:      bootSystem(boot, static),
		CoreOptions: coreOpts,
		State:       state,
	}
	defer s.Close()
	pure := s.SaveFiles(saveDir, nil).PureZip
	before := zipEntries(pure)
	err = launch(env, s)
	keepGuestChanges(pure, before) // before a temporary save folder is removed
	return env, err
}

// playSaves is the folder Play keeps archive's saves in, created: GameSaveDir's
// when a save directory is configured or found (or doszer is set up, then
// its cache), else "", for a temporary one.
func playSaves(archive, configured string) (string, error) {
	base, flat, err := SaveBase(archive, configured)
	if err != nil {
		return "", err
	}
	if base == "" && config.Configured() {
		if base, err = config.CacheSaveDir(); err != nil {
			return "", err
		}
	}
	if base == "" {
		return "", nil
	}
	dir := base
	if !flat {
		if dir, err = SaveFolder(archive, base); err != nil {
			return "", err
		}
	}
	return dir, os.MkdirAll(dir, 0o755)
}

// PlayRuntime boots a shell or an OS image from the system directory with
// no game on it, as DOSBox Pure would, for debugging it. kind is "shell"
// or "os"; name is the system-directory path without extension, as in
// boot.shell and boot.os. The content is an archive holding only the
// AUTOBOOT.DBP that starts it, plus with, a file to look at in the guest
// (writeRuntimeContent); saves are temporary (a fresh session), and an OS
// image runs under Discard like Play's. It returns the file dropped on the
// window, if any: the core can't be loaded twice in a process (a second
// libretro.Run segfaults), so the caller runs the next session in a new
// one.
func PlayRuntime(kind, name, systemDir string, options map[string]string, with string) (Env, string, error) {
	var boot manifest.Boot
	switch kind {
	case "shell":
		boot.Shell = name
	case "os":
		boot.OS = name
	default:
		return Env{}, "", fmt.Errorf("runtime kind %q: want shell or os", kind)
	}
	if systemDir == "" {
		if env, err := Discover("", ""); err == nil {
			systemDir = env.SystemDir
		}
	}
	if systemDir == "" {
		return Env{}, "", fmt.Errorf("a %s boots from the system directory, and none is configured or found (set paths.system or pass --system-dir)", kind)
	}
	var err error
	if kind == "os" {
		_, err = osImagePath(systemDir, name)
	} else {
		_, err = shellPath(systemDir, name)
	}
	if err != nil {
		return Env{}, "", err
	}
	coreOpts, err := sessionOptions(options)
	if err != nil {
		return Env{}, "", err
	}
	saveDir, err := os.MkdirTemp("", "doszer-saves-")
	if err != nil {
		return Env{}, "", err
	}
	dir, err := os.MkdirTemp("", "doszer-run-")
	if err != nil {
		os.RemoveAll(saveDir)
		return Env{}, "", err
	}
	done1, done2 := interrupt.Remove(dir), interrupt.Remove(saveDir)
	defer func() {
		os.RemoveAll(dir)
		os.RemoveAll(saveDir)
		done1()
		done2()
	}()
	env, err := Discover(systemDir, saveDir)
	env.Temporary = true
	if err != nil {
		return Env{}, "", err
	}
	base := filepath.Base(filepath.FromSlash(name))
	content := filepath.Join(dir, base+".dosz")
	title := base
	if with != "" {
		title += " + " + filepath.Base(with)
	}
	if err := writeRuntimeContent(content, &boot, with, kind == "os"); err != nil {
		return env, "", err
	}
	s := &Session{
		unregister:  func() {},
		Name:        base,
		Content:     content,
		Dir:         dir,
		Title:       "Doszer (" + title + ")",
		System:      base,
		CoreOptions: coreOpts,
		AllowDrop:   true,
	}
	err = launch(env, s)
	return env, s.Dropped, err
}

// writeRuntimeContent writes the content of a runtime session to path: an
// AUTOBOOT.DBP that boots boot, and the file dropped on the window if any,
// to look at in the guest. An archive's files go in as they are, except
// what would start something by itself: its own AUTOBOOT.DBP and
// DOSBOX.BAT are left out and, for an OS image, its WINDOWS.BAT (which
// the image runs at startup, then shuts down; spec §12) is renamed
// WINDOWS.BAK. Any other file goes in whole, a disc image mounted at
// startup.
func writeRuntimeContent(path string, boot *manifest.Boot, dropped string, osImage bool) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	zw := zipw.New(f)
	b := *boot
	if dropped != "" {
		zr, zerr := zip.OpenReader(dropped)
		if zerr == nil {
			defer zr.Close()
			for _, e := range zr.File {
				if strings.HasSuffix(e.Name, "/") || strings.EqualFold(e.Name, "AUTOBOOT.DBP") || strings.EqualFold(e.Name, "DOSBOX.BAT") {
					continue
				}
				name := e.Name
				if osImage && strings.EqualFold(name, "WINDOWS.BAT") {
					name = "WINDOWS.BAK"
				}
				rc, err := e.Open()
				if err != nil {
					return fmt.Errorf("%s: %s: %w", dropped, e.Name, err)
				}
				err = zw.Add(name, rc, true, e.Modified)
				rc.Close()
				if err != nil {
					return fmt.Errorf("%s: %s: %w", dropped, e.Name, err)
				}
			}
		} else {
			in, err := os.Open(dropped)
			if err != nil {
				return err
			}
			defer in.Close()
			if fi, err := in.Stat(); err != nil || fi.IsDir() {
				return fmt.Errorf("%s: not a file", dropped)
			}
			b.Disc = filepath.Base(dropped)
			if err := zw.Add(b.Disc, in, true, build.Epoch); err != nil {
				return err
			}
		}
	}
	if err := addData(zw, "AUTOBOOT.DBP", build.BuildAutoboot(&b)); err != nil {
		return err
	}
	return zw.Close()
}

// shellPath finds the shell archive name is in systemDir.
func shellPath(systemDir, name string) (string, error) {
	for _, ext := range []string{".dosz", ".DOSZ"} {
		p := filepath.Join(systemDir, filepath.FromSlash(name)+ext)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("shell %s not found in %s", name, systemDir)
}

// sessionOptions is playOptions plus extra, whose keys may omit the
// dosbox_pure_ prefix.
func sessionOptions(extra map[string]string) (map[string]string, error) {
	opts := make(map[string]string, len(playOptions)+len(extra))
	for k, v := range playOptions {
		opts[k] = v
	}
	for k, v := range extra {
		if !strings.HasPrefix(k, "dosbox_pure_") {
			k = "dosbox_pure_" + k
		}
		if _, fixed := playOptions[k]; fixed {
			return nil, fmt.Errorf("option %s: archives run with %s = %s (specification §12)", k, k, playOptions[k])
		}
		opts[k] = v
	}
	return opts, nil
}

// readArchive returns the first line of archive's AUTOBOOT.DBP (what
// DOSBox Pure starts: dosbox_pure_run.h, ReadAutoBoot), or "" if it has
// none, and the game's name from its embedded manifest, else fallback.
// static is the runtime the archive contains (its root RUNTIME.TOML,
// "Name Version"), or "". It also checks that archive is a ZIP at all.
func readArchive(archive, fallback string) (boot, name, static string, err error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return "", "", "", fmt.Errorf("%s: %w", archive, err)
	}
	defer zr.Close()
	name = fallback
	for _, f := range zr.File {
		switch {
		case strings.EqualFold(f.Name, "AUTOBOOT.DBP"):
			data, err := readSmall(f)
			if err != nil {
				return "", "", "", fmt.Errorf("%s: AUTOBOOT.DBP: %w", archive, err)
			}
			line, _, _ := strings.Cut(string(data), "\n")
			boot = strings.TrimRight(line, "\r")
		case strings.EqualFold(f.Name, "RUNTIME.TOML"):
			if data, err := readSmall(f); err == nil {
				if r, err := dosruntime.Parse(data); err == nil {
					static = r.Label()
				}
			}
		case f.Name == manifest.FileName:
			// Only for the title: a manifest that doesn't parse leaves
			// the fallback.
			if data, err := readSmall(f); err == nil {
				if m, err := manifest.Parse(data, fallback); err == nil {
					name = m.Name
				}
			}
		}
	}
	return boot, name, static, nil
}

// readSmall reads an archive entry of at most 1 MiB.
func readSmall(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 1<<20))
}

// bootSystem is what boot ("O*name", "S*name") starts, as the status bar
// names it: the shell or image's name; for neither, the runtime the
// archive contains (static, "Name Version") marked "static", else
// "No runtime".
func bootSystem(boot, static string) string {
	if kind, p, ok := strings.Cut(boot, "*"); ok && (kind == "O" || kind == "S") {
		return strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	}
	if static != "" {
		return static + " (static)"
	}
	return "No runtime"
}
