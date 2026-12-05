// Package lint finds what makes an archive worse without making it
// wrong: verify checks it against the specification, lint against
// good practice (an icon, identified discs, a boot system new enough
// for its programs, the right extension, a gamepad mapping that keeps the
// menu in reach).
package lint

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/chain"
	"github.com/DemiCloud/doszer/internal/imports"
	"github.com/DemiCloud/doszer/internal/info"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/padmap"
	"github.com/DemiCloud/doszer/internal/platform"
	"github.com/DemiCloud/doszer/internal/runtime"
	"github.com/DemiCloud/doszer/internal/wikidata"
)

// Finding is one thing lint found.
type Finding struct {
	Check   string `json:"check" yaml:"check" toml:"check"` // the check's name: manifest, icon, media, audio, chain, os, imports, type, start, pad, ids
	Message string `json:"message" yaml:"message" toml:"message"`
}

// Checks are the checks' names, in the order they run.
var Checks = []string{"manifest", "icon", "media", "audio", "chain", "os", "imports", "type", "start", "pad", "ids"}

// Check lints the archive at path; systemDir is where shells and OS
// images are (empty: the chain's system isn't looked for).
func Check(path, systemDir string) ([]Finding, error) {
	r, err := info.Read(path)
	if err != nil {
		return nil, err
	}
	c := chain.Resolve(path)
	c.Locate(systemDir)
	users := 0
	for _, u := range chain.UsedBy(filepath.Dir(path), path) {
		if l := chain.Resolve(u).Links; len(l) > 1 && strings.EqualFold(l[1].Path, c.Links[0].Path) {
			users++
		}
	}
	out := check(r, c, users, systemDir != "")
	return append(out, missing(r, c)...), nil
}

// missing is the "imports" check: functions the archive's programs import
// from a library the booted shell carries, that the shell's copy lacks.
// Only shells are judged: an OS image's files are inside a disk image.
func missing(r *info.Report, c *chain.Chain) []Finding {
	if c.Kind != chain.KindShell || c.System == "" || r.Programs == 0 {
		return nil
	}
	rep, _, err := imports.ScanCached(r.Path)
	if err != nil {
		return nil
	}
	prov, _, err := imports.ProvidedCached(c.System)
	if err != nil {
		return nil
	}
	var out []Finding
	for _, m := range imports.MissingFrom(rep, prov) {
		list := m.Funcs
		more := ""
		if len(list) > 5 {
			list, more = list[:5], fmt.Sprintf(" and %d more", len(list)-5)
		}
		out = append(out, Finding{"imports", fmt.Sprintf("%s lacks %s from %s: %s%s", c.Boot, plural(len(m.Funcs), "function"), m.DLL, strings.Join(list, ", "), more)})
	}
	return out
}

// check is Check over what it read: r the archive's report, c its chain,
// users how many archives beside it name it as their parent, located
// whether c's system was looked for.
func check(r *info.Report, c *chain.Chain, users int, located bool) []Finding {
	var out []Finding
	add := func(check, format string, a ...any) {
		out = append(out, Finding{check, fmt.Sprintf(format, a...)})
	}
	parent := strings.EqualFold(filepath.Ext(r.Path), ".dosp")

	if r.Manifest == nil {
		add("manifest", "no embedded manifest (DOSZ.TOML): repack --manifest adds one")
	}
	if !parent && r.Icon == "" {
		add("icon", "no icon (DOSZ.ICO)")
	}
	for _, d := range r.Discs {
		if d.Media == nil {
			add("media", "%s: not identified by a [[source.media]] entry", d.Path)
		}
		if d.WAV > 0 && (r.Manifest == nil || r.Manifest.Pack.Audio != "wav") { // asked for (Redump checks need it)
			add("audio", "%s: %s in WAV (Ogg Vorbis is smaller)", d.Path, plural(d.WAV, "audio track"))
		}
	}
	if b := c.Broken(); b != "" && (located || (c.Kind != chain.KindShell && c.Kind != chain.KindOS)) {
		add("chain", "%s", b)
	}

	// What its own programs need against what it boots.
	need := r.Need.Game
	if r.Programs > 0 && !r.Need.DOS && need.Platform != platform.NotProgram && need.Platform != platform.DOS {
		switch {
		case c.Kind == chain.KindDOS && r.Runtime != nil && !parent:
			// An embedded runtime (spec §13.2): the archive boots its own.
			f := install.SystemFile{Name: r.Runtime.Name, Shell: true, Runtime: r.Runtime}
			if !f.Runs(need) {
				add("os", "its programs need %s; it embeds %s (%s)", need, r.Runtime.Name, f.Provided())
			}
		case c.Kind == chain.KindDOS:
			if c.BootFrom >= 0 || !parent {
				add("os", "its programs need %s; it boots DOS", need)
			}
		case c.Kind == chain.KindShell, c.Kind == chain.KindOS:
			f := install.SystemFile{Name: c.Boot, Shell: c.Kind == chain.KindShell}
			if c.System != "" {
				f.Runtime, _ = runtime.Read(c.System, f.Shell) // what it declares it provides
			}
			if !f.Runs(need) {
				add("os", "its programs need %s; it boots %s (%s)", need, c.Boot, f.Provided())
			}
		}
	}

	switch {
	case !parent && users > 0 && r.Programs == 0:
		add("type", "a parent of %s with no programs of its own: doszer convert makes it .dosp", plural(users, "archive"))
	case parent && users == 0:
		add("type", "a parent no archive beside it uses")
	}
	if !parent && c.Kind == chain.KindDOS && c.Boot == "" && r.Programs > 0 {
		add("start", "no program to start (boot.exec): it opens DOSBox Pure's start menu")
	}
	// [ids] (spec §5.13): none, though the built-in Wikidata snapshot has
	// exactly one game of the archive's name.
	if m := r.Manifest; m != nil && !parent && len(m.IDs.URLs()) == 0 {
		if gs := wikidata.Find(m.Name, 0); len(gs) == 1 {
			add("ids", "no [ids]: Wikidata's %s (%d, %s) has this name; Info's Save IDs adds them", gs[0].Label, gs[0].Year, gs[0].IDs.Wikidata)
		}
	}
	if r.Manifest != nil {
		pads := r.Manifest.Pads()
		valid := true
		for _, p := range pads {
			valid = valid && len(p.Validate()) == 0 // verify reports an invalid one
		}
		if valid {
			for _, w := range padmap.Warnings(pads) {
				add("pad", "%s", w)
			}
		}
	}
	return out
}

func plural(n int, s string) string {
	if n == 1 {
		return "1 " + s
	}
	return fmt.Sprintf("%d %ss", n, s)
}
