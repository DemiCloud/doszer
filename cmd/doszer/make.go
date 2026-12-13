package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/corkinstall"
	"github.com/DemiCloud/doszer/internal/dump"
	"github.com/DemiCloud/doszer/internal/flow"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/platform"
	"github.com/DemiCloud/doszer/internal/runlog"
	"github.com/DemiCloud/doszer/internal/start"
)

// runMake implements `doszer make`: the window's Import a disc and
// Build a folder, from a terminal. Each step is a doszer command of its
// own, run as the window runs it - the commands internal/flow plans -
// all one session in the logs.
func runMake(args []string) error {
	fs := newFlags("make")
	drive := fs.String("drive", "", "")
	floppy := fs.String("floppy", "", "")
	discs := fs.Int("discs", 1, "")
	from := fs.StringArray("from", nil, "")
	cork := fs.String("cork", "", "")
	scanDisc := fs.Bool("scan", false, "")
	components := fs.StringArray("component", nil, "")
	sets := fs.StringArray("set", nil, "")
	audio := fs.String("audio", "", "")
	boot := fs.String("boot", "", "")
	osImage := fs.String("os", "", "")
	flatten := fs.Bool("flatten", false, "")
	inst := fs.Bool("install", false, "")
	program := fs.String("start", "", "")
	display := fs.String("display", "", "")
	dir := fs.String("dir", "", "")
	romDir := fs.String("rom-dir", "", "")
	layout, folders := layoutFlags(fs)
	systemDir := fs.String("system-dir", "", "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	const help = `doszer make - make an archive from a CD, a floppy disk, a disc image, a game's archive or folder

Usage: doszer make [options] --drive DRIVE | --floppy DRIVE | --from FILE... NAME [OUTPUT.dosz]
       doszer make [options] --cork MANIFEST [--from DISC...] NAME [OUTPUT.dosz]
       doszer make [options] --scan --from DISC... NAME [OUTPUT.dosz]
       doszer make [options] DIR [OUTPUT.dosz]

Options:
      --audio FMT         CD audio encoding: ogg or wav
      --boot MODEL        boot model: dos, shell or os (default: from the programs)
      --component NAME    --cork: component to install (repeatable)
      --cork MANIFEST     install from the discs by a Cork manifest (--from: the discs)
      --dir PATH          install: the folder to extract when several changed
      --discs N           --drive, --floppy: discs or disks to dump, asking for each (default: 1)
      --display MODE      Windows 9x: switch to WxHxBPP first (640x480x8: 256 colours)
      --drive DRIVE       dump the CD in DRIVE
  -n, --dry-run           print the first commands without running them
      --flatten           collapse single-folder chains, recording it in the manifest
      --floppy DRIVE      dump the floppy disk in DRIVE
      --from FILE         import a disc or floppy image or a game's archive (repeatable, one per disc)
      --install           run the game's setup in DOSBox Pure first
      --os PATH           OS image for Windows 9x, in the system directory, without extension
      --scan              install from the first --from disc without a manifest (see replay --scan)
      --set NAME=VALUE    --cork: placeholder value (repeatable)
      --start PROGRAM     program the game starts with (default: asked, else the likely one)
` + flagROMDir + flagLayout + flagFolders + flagSystemDir + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 2); !ok {
		return err
	}
	n := 0
	if *scanDisc {
		if *cork != "" || *drive != "" || *floppy != "" || *inst {
			return errors.New("--scan excludes --cork, --drive, --floppy and --install")
		}
		if len(*from) == 0 {
			return errors.New("--scan needs the disc with --from")
		}
	}
	if *cork != "" {
		if *drive != "" || *floppy != "" {
			return errors.New("--cork takes its discs with --from, not --drive or --floppy")
		}
		if *inst {
			return errors.New("--cork and --install exclude each other")
		}
	} else if len(*components) > 0 || len(*sets) > 0 {
		return errors.New("--component and --set need --cork")
	}
	for _, set := range []bool{*drive != "", *floppy != "", len(*from) > 0 && *cork == "" && !*scanDisc} {
		if set {
			n++
		}
	}
	if n > 1 {
		return errors.New("--drive, --floppy and --from exclude each other")
	}
	if *floppy != "" {
		*drive = *floppy
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	if cfg.Layout, err = layoutOf(fs, cfg.Layout, *layout, *folders); err != nil {
		return err
	}
	m := &maker{session: runlog.NewSession(time.Now()), format: fsString(fs, "format"), dryRun: *dryRun}
	o := flow.Options{Drive: *drive, Floppy: *floppy != "", Discs: *discs, Files: *from, Boot: *boot, OS: *osImage, Audio: *audio, SystemDir: stringOr(*systemDir, cfg.Paths.System)}

	// Where it comes from: a drive or files (dumped or imported into a
	// source folder), or a folder built where it is.
	target := fs.Arg(0)
	temp := false
	metaStart := false // program is the manifest's [meta] start
	if *cork != "" {
		o.Cork, o.Components, o.Sets = *cork, *components, *sets
		if o.KeepDisc, err = corkinstall.KeepsDisc(*cork); err != nil {
			return err
		}
		if *program == "" {
			// The manifest says what the game starts with; its case is
			// matched against the installed tree below.
			_, st, err := corkinstall.Meta(*cork)
			if err != nil {
				return err
			}
			*program, metaStart = st, st != ""
		}
	}
	o.Scan = *scanDisc
	switch {
	case *drive != "" || len(o.Files) > 0 || o.Cork != "":
		o.Name = target
		name := manifest.SafeName(target)
		if name == "" {
			return fmt.Errorf("%q: no name for a folder", target)
		}
		if o.Cork == "" && !o.Scan && len(o.Files) == 1 && dump.IsArchive(o.Files[0]) {
			if k, err := dump.ArchiveKind(o.Files[0]); err == nil && k == dump.ArchiveDoszer {
				// Already a doszer archive: rebuilt as it is.
				out, err := makeOutput(fs, cfg, *romDir, name, func() (string, error) { return flow.ArchiveSystem(o.Files[0], o.SystemDir) })
				if err != nil {
					return err
				}
				if !m.dryRun {
					if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
						return err
					}
				}
				return m.run(flow.Repack(o.Files[0], out))
			}
		}
		srcs := config.SourcesDirOf(cfg)
		if srcs.Path == "" {
			d, err := os.MkdirTemp("", "doszer-source-")
			if err != nil {
				return err
			}
			defer func() {
				if temp {
					os.RemoveAll(d)
				}
			}()
			srcs.Path, temp = d, true
		}
		o.Source = filepath.Join(srcs.Path, name)
		o.Init = true
	default:
		fi, err := os.Stat(target)
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return fmt.Errorf("%s: not a folder (--from takes a disc image or archive)", target)
		}
		o.Source, o.Folder = target, true
		o.Name = filepath.Base(filepath.Clean(target))
		if mf, err := manifest.Load(target); err == nil {
			o.Name = mf.Name
		} else {
			o.Init = true
		}
	}
	// The archive's folder: under a subfolder per system, its system's,
	// known once init has chosen the boot model.
	output := func() (string, error) {
		return makeOutput(fs, cfg, *romDir, manifest.SafeName(o.Name), func() (string, error) { return flow.SourceSystem(o.Source, o.SystemDir) })
	}
	later := cfg.Layout.Systems && fs.NArg() < 2 && o.Init // the manifest isn't written yet
	if later {
		if _, err := makeOutput(fs, cfg, *romDir, "", func() (string, error) { return "", nil }); err != nil {
			return err // no ROM folder: said before anything is dumped
		}
	} else if _, err := output(); err != nil {
		return err
	}

	if m.dryRun {
		steps := flow.Prepare(o)
		if *inst {
			steps = append(steps, flow.Install(o.Source, o.SystemDir, *dir, "")...)
		}
		if *program != "" {
			steps = append(steps, flow.Start(o.Source, *program, *display, o.SystemDir))
		}
		if later {
			return m.printSteps(steps, *program, *inst || o.Folder, "# build: into its system's folder, once init has chosen the boot model")
		}
		out, err := output()
		if err != nil {
			return err
		}
		return m.printSteps(append(steps, flow.Build(o.Source, out, *flatten, false, o.SystemDir)), *program, *inst || o.Folder, "")
	}

	for _, st := range flow.Prepare(o) {
		if err := m.run(st); err != nil {
			return err
		}
	}
	if o.Cork != "" || o.Scan {
		if metaStart {
			// Cork's start need not match the tree's case; doszer start does.
			if *program, err = corkinstall.ResolveStart(o.Source, *program); err != nil {
				return err
			}
		}
		if *boot == "" && *program != "" && o.OS == "" {
			// A disc with DOS and Windows programs gets the DOS model from
			// init; the start program says which one the game runs.
			if win, err := startsWin32(o.Source, *program); err != nil {
				return err
			} else if win {
				o.Boot = "os"
				if err := m.run(flow.Init(o)); err != nil {
					return err
				}
				*boot = "os"
			}
		}
		if err := checkOS(o.Source, *boot, o.OS, o.SystemDir); err != nil {
			return err
		}
	}
	if *inst {
		if err := m.install(o, *dir); err != nil {
			return err
		}
	}
	if *program != "" || *inst || o.Scan || o.Folder && flow.HasInstalledPrograms(o.Source) {
		if err := m.chooseStart(o.Source, *program, *display, o.SystemDir); err != nil {
			return err
		}
	}
	out, err := output()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { // a system's subfolder, the first time
		return err
	}
	if err := m.run(flow.Build(o.Source, out, *flatten, false, o.SystemDir)); err != nil {
		return err
	}
	if temp {
		fmt.Fprintf(stderr, "Removed the temporary source %s (set paths.sources to keep sources)\n", o.Source)
	}
	return nil
}

// checkOS fails when the replayed tree at source needs an OS image (Win32
// programs, no DOS version) and init found none, so make doesn't build an
// archive that can't boot Windows. boot and osImage are --boot and --os.
func checkOS(source, boot, osImage, systemDir string) error {
	m, err := manifest.Load(source)
	if err != nil {
		return err
	}
	if m.Boot.OS != "" || m.Boot.Shell != "" || osImage != "" || boot != "" && boot != "os" {
		return nil
	}
	progs, err := platform.Scan(source)
	if err != nil {
		return err
	}
	need := platform.Needs(progs)
	if need.Game.Platform != platform.Win32 || need.DOS && boot == "" {
		return nil
	}
	image := "Windows 98"
	if need.Game.Less(platform.Target{Platform: platform.Win32, Major: 4, Minor: 10}) {
		image = "Windows 95 or 98"
	}
	if systemDir == "" {
		systemDir = config.FindSystemDir().Path
	}
	if systemDir == "" {
		systemDir = "(none found)"
	}
	return fmt.Errorf("the game needs %s and no %s image or Windows 9x shell (Cork) is in the system directory %s: put one there, or give --os IMAGE (or set defaults.os)", need, image, systemDir)
}

// printSteps prints a dry run's steps, then note, if any.
func (m *maker) printSteps(steps []flow.Step, program string, chooses bool, note string) error {
	for _, st := range steps {
		if st.Prompt != "" {
			fmt.Fprintf(stdout, "# %s\n", st.Prompt)
			continue
		}
		fmt.Fprintln(stdout, runlog.CommandLine(st.Args))
	}
	if program == "" && chooses {
		fmt.Fprintln(stdout, "# start: chosen once the game is installed")
	}
	if note != "" {
		fmt.Fprintln(stdout, note)
	}
	return nil
}

// fsString is a string flag's value.
func fsString(fs interface{ GetString(string) (string, error) }, name string) string {
	v, _ := fs.GetString(name)
	return v
}

// makeOutput is the archive make writes: OUTPUT, else NAME.dosz in the
// ROM folder (--rom-dir, else the first configured or found), in the
// subfolder of the game's system (from system) under layout.systems.
func makeOutput(fs interface {
	NArg() int
	Arg(int) string
}, cfg config.Config, romDir, name string, system func() (string, error)) (string, error) {
	if fs.NArg() == 2 {
		return fs.Arg(1), nil
	}
	dirs := config.ROMDirsOf(cfg, romDir)
	if len(dirs) == 0 {
		return "", errors.New("no ROM folder: give OUTPUT.dosz, --rom-dir or paths.roms")
	}
	sys := ""
	if cfg.Layout.Systems {
		var err error
		if sys, err = system(); err != nil {
			return "", err
		}
	}
	return flow.Output(dirs[0].Path, cfg.Layout, sys, name+".dosz"), nil
}

// maker runs make's steps.
type maker struct {
	session string
	format  string // --format, passed on
	dryRun  bool
	in      *bufio.Reader
}

// interactive reports whether make can ask: its input is a terminal.
func interactive() bool { return isTerminal(os.Stdin) }

func (m *maker) ask(q string) string {
	if m.in == nil {
		m.in = bufio.NewReader(os.Stdin)
	}
	fmt.Fprint(stderr, q)
	l, _ := m.in.ReadString('\n')
	return strings.TrimSpace(l)
}

// run runs a step: a doszer command of its own, in this session, its
// output the terminal's; or a prompt, waited on.
func (m *maker) run(st flow.Step) error {
	if st.Prompt != "" {
		if !interactive() {
			if st.Prompt == flow.InstallPrompt {
				return nil // the session's window says what to do
			}
			return fmt.Errorf("%s (needs a terminal to wait)", st.Prompt)
		}
		m.ask(strings.Replace(st.Prompt, "then Continue", "then press Enter", 1) + " ")
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := st.Args
	if m.format != "" {
		args = append([]string{args[0], "--format", m.format}, args[1:]...)
	}
	fmt.Fprintf(stderr, "==> %s\n", runlog.CommandLine(args))
	cmd := exec.Command(exe, args...)
	cmd.Env = append(append(os.Environ(), runlog.SessionEnv+"="+m.session), st.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("doszer %s failed: %w", args[0], err)
	}
	return nil
}

// install runs the setup, then, if its changes spanned folders none of
// which stood out, extracts the one chosen: asked, or --dir.
func (m *maker) install(o flow.Options, dir string) error {
	f, err := os.CreateTemp("", "doszer-install-*.json")
	if err != nil {
		return err
	}
	f.Close()
	result := f.Name()
	defer os.Remove(result)
	steps := flow.Install(o.Source, o.SystemDir, dir, result)
	if err := m.run(steps[0]); err != nil {
		return err
	}
	err = m.run(steps[1])
	if err == nil {
		return nil
	}
	r := install.ReadRetry(result)
	if r == nil {
		return err
	}
	if !interactive() {
		return fmt.Errorf("%w: choose the folder with --dir", err)
	}
	fmt.Fprintf(stderr, "The setup changed files in %s:\n", plural(len(r.Folders), "folder"))
	for i, fo := range r.Folders {
		fmt.Fprintf(stderr, "  %d  %s (%s, %s)\n", i+1, fo.Name, plural(fo.Files, "file"), size(fo.Bytes))
	}
	n, aerr := strconv.Atoi(m.ask(fmt.Sprintf("The game's folder [1-%d]: ", len(r.Folders))))
	if aerr != nil || n < 1 || n > len(r.Folders) {
		return errors.New("no folder chosen")
	}
	if err := m.run(flow.Extract(o.Source, o.SystemDir, r, r.Folders[n-1].Name)); err != nil {
		return err
	}
	os.Remove(r.From)
	if r.Content != "" {
		os.RemoveAll(filepath.Dir(r.Content))
	}
	return nil
}

// chooseStart sets the program the game starts with: program, else the
// one chosen from the candidates (asked, the likely one the default),
// else the likely one; nothing when the current one is kept.
func (m *maker) chooseStart(source, program, display, systemDir string) error {
	if program != "" {
		return m.run(flow.Start(source, program, display, systemDir))
	}
	cs, _, err := start.Candidates(source)
	if err != nil {
		return err
	}
	if len(cs) == 0 {
		return nil
	}
	def := -1
	for i, c := range cs {
		if c.Current {
			def = i
			break
		}
		if c.Likely && def < 0 {
			def = i
		}
	}
	choice := def
	if interactive() {
		fmt.Fprintln(stderr, "Programs the game could start with:")
		for i, c := range cs {
			mark := " "
			if i == def {
				mark = "*"
			}
			line := fmt.Sprintf(" %s%2d  %s", mark, i+1, c.Path)
			if c.Runs != "" {
				line += " (runs " + c.Runs + ")"
			}
			fmt.Fprintln(stderr, line)
		}
		q := fmt.Sprintf("Start with [1-%d", len(cs))
		if def >= 0 {
			q += fmt.Sprintf(", Enter for %d", def+1)
		}
		if a := m.ask(q + "]: "); a != "" {
			n, err := strconv.Atoi(a)
			if err != nil || n < 1 || n > len(cs) {
				return fmt.Errorf("%q: not one of the programs", a)
			}
			choice = n - 1
		}
	}
	if choice < 0 {
		fmt.Fprintln(stderr, "No start program chosen: init's stays (--start sets one)")
		return nil
	}
	if cs[choice].Current && display == "" {
		return nil
	}
	return m.run(flow.Start(source, cs[choice].Path, display, systemDir))
}

// startsWin32 reports whether program, a path in the tree at source, is a
// Win32 program, and the manifest there has no shell or OS image yet.
func startsWin32(source, program string) (bool, error) {
	m, err := manifest.Load(source)
	if err != nil {
		return false, err
	}
	if m.Boot.Shell != "" || m.Boot.OS != "" {
		return false, nil
	}
	progs, err := platform.Scan(source)
	if err != nil {
		return false, err
	}
	for _, p := range progs {
		if strings.EqualFold(p.Path, program) {
			return p.Target.Platform == platform.Win32, nil
		}
	}
	return false, nil
}
