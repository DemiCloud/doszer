package platform

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/iso9660"
)

// Installer is an install program in a source: on one of its disc images,
// or among its own files.
type Installer struct {
	Disc   string // the disc image, relative to the source; "" for the source's own files
	Path   string // slash-separated, on the disc or in the source
	Target Target
}

// installerName matches what a game's install program is called.
var installerName = regexp.MustCompile(`(?i)^(install|instal|setup)\.(exe|com|bat)$`)

// batchInternal are commands DOS runs itself, or DOSBox Pure has on Z:,
// which a batch file needn't find beside it.
var batchInternal = map[string]bool{"copy": true, "md": true, "mkdir": true, "rd": true, "rmdir": true,
	"del": true, "erase": true, "ren": true, "rename": true, "type": true, "dir": true, "choice": true,
	"pause": true, "ver": true, "vol": true, "date": true, "time": true, "for": true, "mem": true,
	"mount": true, "imgmount": true}

// Installers returns the install programs (INSTALL, SETUP; .EXE, .COM or
// .BAT) in dir's files and on its disc images that run on one of plats:
// first by plats' order (Win16 as good as Win32 when Win32 is first: Windows
// 9x runs both, and a 16-bit SETUP in the root is the game's), then the shallowest first, then INSTALL before SETUP.
// A batch file is a DOS program, and counts only if the first program it
// runs is beside it: a disc may carry a copy of a subfolder's INSTALL.BAT
// in its root, where the programs it calls aren't.
func Installers(dir string, plats ...Platform) []Installer {
	rank := func(p Platform) int {
		for i, q := range plats {
			if p == q {
				if p == Win16 && len(plats) > 1 && plats[0] == Win32 {
					return 0 // a Windows 9x image runs both alike
				}
				return i
			}
		}
		return -1
	}
	var out []Installer
	add := func(disc, p string, siblings []string, open func() (io.ReadCloser, error)) {
		name := path.Base(p)
		if !installerName.MatchString(name) {
			return
		}
		rc, err := open()
		if err != nil {
			return
		}
		defer rc.Close()
		var t Target
		if strings.EqualFold(path.Ext(name), ".bat") {
			data, err := io.ReadAll(io.LimitReader(rc, 64<<10))
			if err != nil || !batchRunnable(string(data), siblings) {
				return
			}
			t = Target{Platform: DOS}
		} else {
			t = Classify(name, rc)
		}
		if rank(t.Platform) >= 0 {
			out = append(out, Installer{disc, p, t})
		}
	}

	var walk func(abs, rel string, depth int)
	walk = func(abs, rel string, depth int) {
		entries, err := os.ReadDir(abs)
		if err != nil || depth > 16 {
			return
		}
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		for _, e := range entries {
			p, r := filepath.Join(abs, e.Name()), path.Join(rel, e.Name())
			switch ext := strings.ToLower(path.Ext(e.Name())); {
			case e.IsDir():
				walk(p, r, depth+1)
			case ext == ".iso":
				discInstallers(r, p, 0, 2048, 0, add)
			case ext == ".cue":
				if bin, base, size, off, ok := cueDataTrack(p); ok {
					discInstallers(r, bin, base, size, off, add)
				}
			default:
				add("", r, names, func() (io.ReadCloser, error) { return os.Open(p) })
			}
		}
	}
	walk(dir, "", 0)

	isInstall := func(p string) bool {
		return strings.HasPrefix(strings.ToLower(path.Base(p)), "instal")
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := rank(a.Target.Platform), rank(b.Target.Platform); ra != rb {
			return ra < rb
		}
		if da, db := strings.Count(a.Path, "/"), strings.Count(b.Path, "/"); da != db {
			return da < db
		}
		if ia, ib := isInstall(a.Path), isInstall(b.Path); ia != ib {
			return ia
		}
		if a.Disc != b.Disc {
			return a.Disc < b.Disc
		}
		return a.Path < b.Path
	})
	return out
}

// discInstallers walks the ISO 9660 file system in the image file p (see
// openDisc), calling add for each file.
func discInstallers(rel, p string, base int64, sectorSize, dataOff int,
	add func(disc, p string, siblings []string, open func() (io.ReadCloser, error))) {
	img, f, err := openDisc(p, base, sectorSize, dataOff)
	if err != nil {
		return
	}
	defer f.Close()
	img.Walk(img.Root(), func(p string, e iso9660.Entry, siblings []iso9660.Entry) error {
		if e.IsDir {
			return nil
		}
		names := make([]string, len(siblings))
		for i, s := range siblings {
			names[i] = s.Name
		}
		add(rel, p, names, func() (io.ReadCloser, error) {
			r, err := img.OpenFile(e)
			if err != nil {
				return nil, err
			}
			return io.NopCloser(r), nil
		})
		return nil
	})
}

// batchRunnable reports whether the first program a batch file runs is
// one of siblings, the files beside it (or is given with a path, or is
// built into DOS, which can't be checked). A batch file that runs nothing
// is runnable.
func batchRunnable(text string, siblings []string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		f := strings.Fields(strings.TrimLeft(strings.TrimSpace(line), "@"))
		if len(f) == 0 || strings.HasPrefix(f[0], ":") {
			continue
		}
		cmd := strings.ToLower(f[0])
		if cmd == "call" && len(f) > 1 {
			cmd = strings.ToLower(f[1])
		}
		if strings.HasPrefix(cmd, `cd\`) || strings.HasPrefix(cmd, "cd/") || strings.HasPrefix(cmd, "cd.") ||
			strings.HasPrefix(cmd, "echo.") || strings.HasSuffix(cmd, ":") {
			continue // "cd\game", "echo.", a drive change
		}
		if batchSkipped[cmd] || batchInternal[cmd] {
			continue
		}
		if strings.ContainsAny(cmd, `\/:`) {
			return true // a path: elsewhere on the disc, or on another drive
		}
		for _, s := range siblings {
			s = strings.ToLower(s)
			ext := path.Ext(s)
			if s == cmd || strings.TrimSuffix(s, ext) == cmd && (ext == ".exe" || ext == ".com" || ext == ".bat") {
				return true
			}
		}
		return false
	}
	return true
}
