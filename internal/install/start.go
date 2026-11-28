package install

import (
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/platform"
)

// StartPrograms lists what an install added or changed under dir that
// could start the game: .BAT, .COM and .EXE files in dir or one folder
// below it, shallowest first, then batch files before programs, then by
// path. Paths are relative to the drive root, slash-separated.
func StartPrograms(changes []Change, dir string) []string {
	dir = strings.Trim(dir, "/")
	type cand struct {
		path         string
		depth, order int
	}
	var cs []cand
	for _, c := range changes {
		if c.Kind == Deleted || !under(c.Path, dir) {
			continue
		}
		rel := c.Path
		if dir != "" {
			rel = c.Path[len(dir)+1:]
		}
		depth := strings.Count(rel, "/")
		if depth > 1 {
			continue
		}
		order := map[string]int{".bat": 0, ".com": 1, ".exe": 2}
		o, ok := order[strings.ToLower(path.Ext(c.Path))]
		if !ok {
			continue
		}
		cs = append(cs, cand{c.Path, depth, o})
	}
	sort.Slice(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		if a.order != b.order {
			return a.order < b.order
		}
		return strings.ToLower(a.path) < strings.ToLower(b.path)
	})
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.path
	}
	return out
}

// DOSPath turns a drive-relative slash path into a DOS path on drive
// ("C:"), e.g. C:\GAME\GO.BAT.
func DOSPath(drive, p string) string {
	return drive + `\` + strings.ToUpper(strings.ReplaceAll(p, "/", `\`))
}

// Installer returns where the session sees the install program most
// likely to install the game in source, e.g. D:\GAME\INSTALL.BAT, and the
// disc it's on if the source has more than one: what to run from DOSBox
// Pure's start menu, which only lists every program, the first one
// selected (dosbox_pure_osd.h, RefreshList). "" if there's none.
//
// The session decides what runs: DOS programs on DOSBox's own DOS, a
// Windows 3.x program first in a shell, a Windows program first in an OS
// image. There the content is D: and a disc E: (bios_disk.cpp,
// fatFromDOSDrive), otherwise the content is C: and a disc D:.
func Installer(source string, m *manifest.Manifest) (prog, disc string) {
	plats := []platform.Platform{platform.DOS}
	content, discDrive := "C:", "D:"
	switch m.Model() {
	case manifest.ModelShell:
		plats = []platform.Platform{platform.Win16, platform.DOS}
	case manifest.ModelOS:
		plats = []platform.Platform{platform.Win32, platform.Win16, platform.DOS}
		content, discDrive = "D:", "E:"
	}
	found := platform.Installers(source, plats...)
	if len(found) == 0 {
		return "", ""
	}
	i := found[0]
	if i.Disc == "" {
		return DOSPath(content, i.Path), ""
	}
	discs := map[string]bool{}
	for _, d := range platform.Discs(source) {
		discs[d.Path] = true
		d.Close()
	}
	if len(discs) > 1 {
		disc = strings.TrimSuffix(filepath.Base(i.Disc), filepath.Ext(i.Disc))
	}
	return DOSPath(discDrive, i.Path), disc
}
