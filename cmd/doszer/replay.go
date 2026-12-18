package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/DemiCloud/doszer/internal/corkinstall"
)

// runReplay implements `doszer replay MANIFEST OUT`.
func runReplay(args []string) error {
	fs := newFlags("replay")
	discs := fs.StringArrayP("disc", "d", nil, "")
	components := fs.StringArray("component", nil, "")
	sets := fs.StringArray("set", nil, "")
	scanDisc := fs.Bool("scan", false, "")
	loose := fs.Bool("loose", false, "")
	save := fs.String("save-manifest", "", "")
	const help = `doszer replay - install from discs by a Cork manifest into a new folder

Usage: doszer replay [options] MANIFEST OUT
       doszer replay --scan [options] -d DISC OUT

Options:
      --component NAME    component to install (repeatable; default: the manifest's)
  -d, --disc FILE         ISO or CUE of the next disc, disc 1 first (repeatable)
      --loose             with --scan: copy the disc's files as they are
      --save-manifest F   with --scan: also write the drafted manifest to F
      --scan              draft the manifest from disc 1 instead of reading one
      --set NAME=VALUE    placeholder value (repeatable)
` + flagFormatText + flagHelp
	min := 2
	if hasFlag(args, "--scan") {
		min = 1
	}
	if ok, err := parse(fs, args, help, min, 2); !ok {
		return err
	}
	if *scanDisc {
		return replayScan(fs.Arg(0), *discs, *components, *sets, *loose, *save)
	}
	if *loose || *save != "" {
		return fmt.Errorf("--loose and --save-manifest need --scan")
	}

	ph, err := parseSets(*sets)
	if err != nil {
		return err
	}
	rep, err := corkinstall.Run(corkinstall.Options{
		Manifest:     fs.Arg(0),
		Out:          fs.Arg(1),
		Discs:        *discs,
		Components:   *components,
		Placeholders: ph,
		NextDisc:     askDisc(),
	})
	endSteps(err)
	if err != nil {
		return err
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}
	fmt.Fprintf(stdout, "%d files written to %s (%s)\n", rep.Files, fs.Arg(1), rep.Hash)
	return nil
}

// askDisc asks on the terminal for each disc not given with --disc; nil
// when stdin is not a terminal.
func askDisc() func(int) (string, error) {
	if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	in := bufio.NewReader(os.Stdin)
	return func(n int) (string, error) {
		fmt.Fprintf(stderr, "Disc %d image (empty to stop): ", n)
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return "", nil
		}
		return strings.Trim(strings.TrimSpace(line), `"'`), nil
	}
}

// parseSets turns NAME=VALUE arguments into a map; a name given twice is
// an error.
func parseSets(sets []string) (map[string]string, error) {
	if len(sets) == 0 {
		return nil, nil
	}
	m := make(map[string]string, len(sets))
	for _, s := range sets {
		name, val, ok := strings.Cut(s, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("--set %q: want NAME=VALUE", s)
		}
		if _, dup := m[name]; dup {
			return nil, fmt.Errorf("--set %s: given twice", name)
		}
		m[name] = val
	}
	return m, nil
}

// hasFlag reports whether args holds the flag name exactly.
func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

// replayScan implements `doszer replay --scan -d DISC OUT`.
func replayScan(out string, discs, components, sets []string, loose bool, save string) error {
	ph, err := parseSets(sets)
	if err != nil {
		return err
	}
	rep, res, err := corkinstall.RunScan(corkinstall.Options{
		Out:          out,
		Discs:        discs,
		Components:   components,
		Placeholders: ph,
		NextDisc:     askDisc(),
	}, loose, save)
	endSteps(err)
	if res != nil {
		for _, n := range res.Notes {
			fmt.Fprintf(stderr, "[NOTE] %s\n", n)
		}
	}
	if err != nil {
		if errors.Is(err, corkinstall.ErrUnknownInstaller) {
			return fmt.Errorf("%w; record its install, or retry with --loose if its files sit on the disc", err)
		}
		return err
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}
	fmt.Fprintf(stdout, "%d files written to %s (%s)\n", rep.Files, out, rep.Hash)
	if res != nil && res.Disc {
		// The game checks for its CD: keep the images in the source.
		for _, d := range discs {
			if err := runDump([]string{"--from", d, out}); err != nil {
				return err
			}
		}
	}
	return nil
}
