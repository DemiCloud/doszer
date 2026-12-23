// Command doszer builds .dosz archives for DOSBox Pure from DOSZ.TOML
// manifests. It is the reference implementation of the DOSZ Manifest
// Specification.
package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/pflag"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/chain"
	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/corkget"
	"github.com/DemiCloud/doszer/internal/dump"
	"github.com/DemiCloud/doszer/internal/env"
	"github.com/DemiCloud/doszer/internal/export"
	"github.com/DemiCloud/doszer/internal/gui"
	"github.com/DemiCloud/doszer/internal/info"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/lint"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/output"
	"github.com/DemiCloud/doszer/internal/platform"
	"github.com/DemiCloud/doszer/internal/prepare"
	"github.com/DemiCloud/doszer/internal/puredos"
	"github.com/DemiCloud/doszer/internal/redump"
	"github.com/DemiCloud/doszer/internal/repack"
	"github.com/DemiCloud/doszer/internal/runlog"
	dosruntime "github.com/DemiCloud/doszer/internal/runtime"
	"github.com/DemiCloud/doszer/internal/start"
	"github.com/DemiCloud/doszer/internal/status"
	"github.com/DemiCloud/doszer/internal/trace"
	"github.com/DemiCloud/doszer/internal/verify"
	"github.com/DemiCloud/doszer/internal/wikidata"
)

// errUsage signals that usage was already printed.
var errUsage = errors.New("usage")

// errQuiet signals that the errors were already reported: exit 1 with
// nothing more to say.
var errQuiet = errors.New("failed")

// stdout and stderr are what doszer prints through: the process's own,
// and a recorded run's transcript (runlog).
var stdout, stderr = runlog.Stdout, runlog.Stderr

// version is set via -ldflags "-X main.version=..." (see Makefile).
var version = "dev"

// homepage is recorded in every archive's comment (spec §8.4).
const homepage = "https://github.com/demicloud/doszer"

// provenance is what build and repack record in the archive comment:
// this doszer.
func provenance() (*build.Provenance, error) {
	return &build.Provenance{Generator: "doszer " + version, Homepage: homepage}, nil
}

type command struct {
	name    string
	summary string
	run     func(args []string) error
}

var commands []command

func init() {
	commands = []command{
		{"dump", "dump a CD or floppy disk into a source directory", runDump},
		{"redump", "show the Redump datfile in use, or check tracks against it", runRedump},
		{"make", "make an archive from a CD, a disc image, a game's archive or folder", runMake},
		{"init", "write a commented DOSZ.TOML into a source directory", runInit},
		{"build", "build an archive from a source directory", runBuild},
		{"install", "run an installer and extract the result into a source", runInstall},
		{"replay", "install from discs by a Cork manifest into a new folder", runReplay},
		{"start", "list or set the program a source's game starts with", runStart},
		{"run", "play an archive in DOSBox Pure", runRun},
		{"trace", "run a game with call tracing on and summarise what it did", runTrace},
		{"repack", "rebuild an archive from its embedded manifest", runRepack},
		{"manifest", "print an archive's embedded manifest", runManifest},
		{"convert", "make an archive a parent (.dosp) or a game (.dosz)", runConvert},
		{"child", "list a parent's programs, or make a game over it starting one", runChild},
		{"set", "change archives' parent, OS image or shell in place", runSet},
		{"pad", "show a game's gamepad mapping, or take the one made in DOSBox Pure", runPad},
		{"cork", "install or update the Cork runtime from its latest release", runCork},
		{"prepare", "make a game-ready copy of a Windows shell or OS image", runPrepare},
		{"info", "show what an archive or source directory holds", runInfo},
		{"deps", "show what archives need: parents, shell or OS image", runDeps},
		{"imports", "list the Windows functions an archive's programs import", runImports},
		{"verify", "check archives against their manifests and the specification", runVerify},
		{"lint", "warn about what makes archives worse without making them wrong", runLint},
		{"export", "copy archives, with what they need, into a frontend's folders or a ZIP", runExport},
		{"logs", "list recorded runs, show one, pack them into a ZIP, or delete them", runLogs},
		{"env", "show the directories, images and tools doszer finds here", runEnv},
		{"config", "show, change or write doszer's configuration", runConfig},
		{"gui", "open the window listing the archives in the ROM directory", runGUI},
		{"associate", "make doszer open .dosz files in Explorer, with its icon", runAssociate},
		{"version", "show the versions of doszer and the programs it embeds", runVersion},
	}
}

func main() {
	defer runlog.Recover()
	redump.UserAgent = "doszer/" + version
	interrupt.Handle()
	status.Enable(os.Stderr)
	if err := run(windowsPaths(os.Args[1:])); err != nil {
		status.Stop()
		if !errors.Is(err, errUsage) && !errors.Is(err, errQuiet) {
			logError(err)
			if detached {
				showError(err) // no console to read it in
			}
		}
		endRun(err)
		os.Exit(1)
	}
	endRun(nil)
}

// endRun ends the run being recorded, if any: the source files it
// changed attached, then its result.
func endRun(err error) {
	recordSourceAfter()
	runlog.Finish(err)
}

func run(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		usage(stdout)
		return nil
	}
	if len(args) == 0 {
		// Started from a desktop, Explorer or a shortcut rather than a
		// shell: the window.
		if !fromTerminal() {
			return runGUI(nil)
		}
		usage(stderr)
		return errUsage
	}
	if args[0] == "-V" || args[0] == "--version" {
		fmt.Fprintln(stdout, "doszer", version)
		return nil
	}

	for _, c := range commands {
		if c.name == args[0] {
			return c.run(args[1:])
		}
	}
	// A file instead of a command: a .dosz is played, so doszer can be
	// the program that opens .dosz files (doszer FILE) - from Explorer,
	// without a console window for the game's length; anything else (a
	// disc image, a game's archive or folder) opens in the window, as if
	// dropped on it.
	if fi, err := os.Stat(args[0]); err == nil {
		fromTerminal()
		if !fi.IsDir() && strings.EqualFold(filepath.Ext(args[0]), ".dosz") && len(args) == 1 {
			return runRun(args)
		}
		return runGUI(args)
	}
	if strings.ContainsAny(args[0], `/\.`) {
		return fmt.Errorf("%s: no such file", args[0])
	}

	usage(stderr)
	return fmt.Errorf("unknown command %q", args[0])
}

// windowsPaths converts WSL paths (/mnt/<drive>/...) in args, or in an
// option's =VALUE, to Windows ones when doszer runs on Windows: a
// Windows doszer started from a WSL shell gets the shell's paths, which
// mean nothing to it. Elsewhere args are returned unchanged.
func windowsPaths(args []string) []string {
	if runtime.GOOS != "windows" {
		return args
	}
	out := make([]string, len(args))
	for i, a := range args {
		prefix, p := "", a
		if strings.HasPrefix(a, "--") {
			if k, v, ok := strings.Cut(a, "="); ok {
				prefix, p = k+"=", v
			}
		}
		out[i] = prefix + wslToWindows(p)
	}
	return out
}

// wslToWindows converts /mnt/d/x/y to D:\x\y; any other path is returned
// unchanged.
func wslToWindows(p string) string {
	if len(p) < 6 || !strings.HasPrefix(p, "/mnt/") {
		return p
	}
	d := p[5]
	if !(d >= 'a' && d <= 'z' || d >= 'A' && d <= 'Z') || len(p) > 6 && p[6] != '/' {
		return p
	}
	return strings.ToUpper(string(d)) + `:\` + strings.ReplaceAll(strings.TrimPrefix(p[6:], "/"), "/", `\`)
}

func usage(w io.Writer) {
	fmt.Fprint(w, "doszer - build .dosz archives for DOSBox Pure from DOSZ.TOML manifests\n\n")
	fmt.Fprint(w, "Usage: doszer COMMAND [options] [ARG...]\n       doszer FILE.dosz\n\nCommands:\n")
	width := 0
	for _, c := range commands {
		width = max(width, len(c.name))
	}
	for _, c := range commands {
		fmt.Fprintf(w, "  %-*s  %s\n", width, c.name, c.summary)
	}
	fmt.Fprint(w, "\nOptions:\n"+flagHelp+flagVersion)
}

// Option lines shared between commands' help.
const (
	flagHelp       = "  -h, --help              show this help\n"
	flagFormatText = "      --format FMT        output: fancy, plain (default: fancy on a terminal)\n"
	flagFormatData = "      --format FMT        output: fancy, plain, json, yaml, toml, csv (default: fancy on a terminal)\n"
	flagVersion    = "  -V, --version           show version\n"
	flagNoLog      = "      --no-log            don't record this run in the logs\n"
	flagOggQuality = "      --ogg-quality N     Ogg Vorbis quality, -1 to 10 (default: build.ogg_quality, else 6)\n"
	flagStrict     = "      --strict            fail on any warning\n"
	flagEmbed      = "      --embed             include the shell's files instead of naming the shell\n" +
		"      --embed-private     embed a shell that is not redistributable (noted in the archive)\n"
	flagFlatten   = "      --flatten           collapse single-folder chains, recording it in the manifest\n"
	flagSaveDir   = "      --save-dir DIR      DOSBox Pure save directory (default: paths.saves, else ./saves, else doszer's once set up)\n"
	flagSystemDir = "      --system-dir DIR    DOSBox Pure system directory (default: paths.system, else ./system, else RetroDECK's)\n"
	flagROMDir    = "      --rom-dir DIR       archive directory (default: paths.roms, else ./roms, else RetroDECK's)\n"
	flagLayout    = "      --layout LAYOUT     games in the archive directory: flat or systems (default: layout.systems)\n"
	flagFolders   = "      --folders LIST      systems' subfolders: DOS,WIN3X,WIN9X (default: layout's)\n"
)

// newFlags returns a command's flag set: GNU-style (pflag), options
// accepted before or after arguments, "--" ending them. pflag's own
// messages are discarded; parse prints the command's help instead.
func newFlags(name string) *pflag.FlagSet {
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.String("format", "", "")
	if _, ok := recorded[name]; ok {
		fs.Bool("no-log", false, "")
	}
	return fs
}

// dataCommands are the commands with a result --format can encode.
var dataCommands = map[string]bool{"start": true, "child": true, "deps": true, "imports": true, "lint": true, "export": true, "info": true, "verify": true, "set": true, "version": true, "env": true, "config": true, "logs": true, "pad": true}

// format is the resolved --format of the command running.
var format = output.Plain

// setFormat resolves fs's --format: the spinner only under fancy, and a
// structured format only for a command with a result to encode.
func setFormat(fs *pflag.FlagSet) error {
	v, _ := fs.GetString("format")
	f, err := output.Parse(v)
	if err != nil {
		return err
	}
	if f.Structured() && !dataCommands[fs.Name()] {
		return fmt.Errorf("%s: --format %s: no result to encode (fancy or plain only)", fs.Name(), f)
	}
	format = f.Resolve(os.Stdout)
	switch {
	case format == output.Fancy && f == output.Fancy:
		status.Force(os.Stderr)
	case format != output.Fancy:
		status.Disable()
	}
	return nil
}

// parse parses args into fs, printing help on -h/--help (ok false, no
// error) or when the argument count is outside [min, max].
func parse(fs *pflag.FlagSet, args []string, help string, min, max int) (ok bool, err error) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			fmt.Fprint(stdout, help)
			return false, nil
		}
		return false, err
	}
	if err := setFormat(fs); err != nil {
		return false, err
	}
	if fs.NArg() < min || fs.NArg() > max {
		fmt.Fprint(stderr, help)
		return false, errUsage
	}
	startRun(fs, args)
	return true, nil
}

// recorded are the commands whose runs are logged (runlog), each with
// the fewest arguments that make it change something: start and child
// with one only list.
var recorded = map[string]int{
	"dump": 1, "init": 1, "build": 1, "install": 1, "start": 2, "repack": 1,
	"convert": 1, "child": 2, "set": 1, "prepare": 1, "export": 1, "pad": 1,
	"replay": 2,
	"run":    0, // a session can die in the core: its crash report needs a run folder
}

// startRun starts recording fs's command, once doszer is set up (until
// then it writes nothing of its own), unless --no-log or a dry run. A
// log that can't be started is a warning, never a failure.
func startRun(fs *pflag.FlagSet, args []string) {
	n, ok := recorded[fs.Name()]
	if !ok || fs.NArg() < n || !config.Configured() {
		return
	}
	if v, _ := fs.GetBool("no-log"); v {
		return
	}
	if v, _ := fs.GetBool("dry-run"); v {
		return
	}
	dir, err := config.LogsDir()
	if err == nil {
		err = runlog.Start(dir, fs.Name(), recordedArgs(args), versions())
	}
	if err != nil {
		fmt.Fprintf(stderr, "[WARN] log not kept: %v\n", err)
		return
	}
	// What the command works on - a source directory, or an archive
	// (repack, set, convert, child) - and the settings in effect for it.
	if src := fs.Arg(0); src != "" {
		if fs.Name() == "dump" { // the folder it dumps into may not exist yet
			abs, _ := filepath.Abs(src)
			runlog.Update(func(r *runlog.Report) { r.Source = abs })
		}
		if fi, err := os.Stat(src); err == nil {
			abs, _ := filepath.Abs(src)
			runlog.Update(func(r *runlog.Report) { r.Source = abs })
			if fi.IsDir() {
				runlog.SettingsFor(src)
				recordSourceBefore(src)
				return
			}
		}
	}
	runlog.SettingsFor("")
}

// recordedArgs are the command's arguments as given (already
// windowsPaths'), without --no-log.
func recordedArgs(args []string) []string {
	out := []string{}
	for _, a := range args {
		if a != "--no-log" {
			out = append(out, a)
		}
	}
	return out
}

// versions are the programs a run's result depends on.
func versions() map[string]string {
	return map[string]string{
		"doszer":      version,
		"dosbox-pure": builtin.DOSBoxPureVersion,
		"redumper":    builtin.RedumperVersion,
	}
}

// endSteps ends the step a command was showing (status), as completed
// unless err, before the command prints its results.
func endSteps(err error) {
	if err != nil {
		status.Stop()
	} else {
		status.Done()
	}
}

// logError writes a timestamped error to stderr.
func logError(err error) {
	fmt.Fprintf(stderr, "[%s] ERROR: %s\n", time.Now().Format("2006-01-02 15:04:05"), errorText(err))
}

// win32Op is the Windows API call Go's os package names in a PathError
// ("GetFileAttributesEx x.dosz: The system cannot find the file
// specified."): noise to the user, who sees the path and the reason.
var win32Op = regexp.MustCompile(`\b(GetFileAttributesEx|CreateFile|FindFirstFile|GetFileType|CreateDirectory|RemoveDirectory|DeleteFile|MoveFileEx|GetFinalPathNameByHandle|ReadDirectoryChanges) `)

// errorText is err's message as logError prints it.
func errorText(err error) string {
	return win32Op.ReplaceAllString(err.Error(), "")
}

// runInit implements `doszer init <source>`.
func runInit(args []string) error {
	fs := newFlags("init")
	var o manifest.TemplateOptions
	fs.StringVar(&o.Exec, "exec", "", "")
	force := fs.BoolP("force", "f", false, "")
	fs.StringVar(&o.Name, "name", "", "")
	noMedia := fs.Bool("no-media", false, "")
	noIcon := fs.Bool("no-icon", false, "")
	noIDs := fs.Bool("no-ids", false, "")
	fs.StringVar(&o.OS, "os", "", "")
	fs.StringVar(&o.Shell, "shell", "", "")
	systemDir := fs.String("system-dir", "", "")
	boot := fs.String("boot", "", "")
	fs.StringVar(&o.Audio, "audio", "", "")
	const help = `doszer init - write a commented DOSZ.TOML into a source directory

Usage: doszer init [options] SOURCE

Options:
      --audio FMT         CD audio encoding: ogg or wav (keeps every track verifiable)
      --boot MODEL        boot model: dos, shell or os (default: from the programs)
      --exec PATH         plain model: DOS program to run at startup
  -f, --force             overwrite an existing manifest
      --name NAME         canonical name (default: source directory name)
      --no-icon           don't look for the game's icon
      --no-ids            don't look the game up (Pure DOS DAT, Wikidata) for its name and [ids]
      --no-media          don't identify disc images in the source
      --os PATH           OS image model: OS image path, without extension
      --shell PATH        shell model: system shell path, without extension
` + flagSystemDir + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}

	source := fs.Arg(0)
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: not a directory", source)
	}

	nameGiven := o.Name != ""
	if o.Name == "" {
		abs, err := filepath.Abs(source)
		if err != nil {
			return err
		}
		o.Name = manifest.SafeName(filepath.Base(abs))
		runlog.Decide("name", o.Name, "the source folder's name")
	}
	if err := manifest.CheckName(o.Name); err != nil {
		return fmt.Errorf("name: %w", err)
	}

	if !*noMedia {
		cfg, err := config.Load(source)
		if err != nil {
			return err
		}
		// Redump's datfile, to record which Redump dump each disc is; none
		// (not embedded or cached) just leaves those fields out.
		var db *redump.DB
		if sel, err := redump.Current(cfg.Build.RedumpDAT); err == nil && sel != nil {
			db = sel.DB
		}
		media, skipped, err := build.IdentifyMedia(source, db)
		endSteps(err)
		if err != nil {
			return err
		}
		for _, s := range skipped {
			fmt.Fprintf(stderr, "[WARN] disc image not identified: %s\n", s)
		}
		if len(media) > 0 {
			fmt.Fprintf(stdout, "Identified %d disc image(s)\n", len(media))
		}
		for _, m := range media {
			if m.RedumpName != "" {
				fmt.Fprintf(stdout, "  %s: matches Redump's %q\n", m.Label, m.RedumpName)
			} else if db != nil {
				fmt.Fprintf(stdout, "  %s: no Redump match\n", m.Label)
			}
		}
		o.Media = media
		audio := 0
		for _, m := range media {
			for _, t := range m.Tracks {
				if t.Type == "audio" {
					audio++
				}
			}
		}
		if audio > 0 && o.Audio != "wav" {
			fmt.Fprintf(stdout, "%s will be Ogg Vorbis, lossy: verify can't check their hashes (--audio wav keeps them checkable)\n", plural(audio, "audio track"))
		}
	}

	if o.Audio != "" && o.Audio != "ogg" && o.Audio != "wav" {
		return fmt.Errorf("--audio %q: want ogg or wav", o.Audio)
	}
	switch *boot {
	case "", "dos", "shell", "os":
	default:
		return fmt.Errorf("--boot %q: want dos, shell or os", *boot)
	}
	if o.Exec == "" && o.Shell == "" && o.OS == "" {
		cfg, err := config.Load(source)
		if err != nil {
			return err
		}
		if err := chooseBoot(&o, source, stringOr(*systemDir, cfg.Paths.System), *boot, cfg); err != nil {
			return err
		}
	} else if *boot != "" {
		return errors.New("--boot chooses a model when --exec, --shell and --os don't")
	}

	if !*noIcon {
		chooseIcon(&o, source)
	}
	// No disc for Redump to name: the source's files may be a Pure DOS
	// DAT set, which gives the game's title and year.
	year := 0
	if len(o.Media) == 0 && !*noIDs {
		status.Step("Matching the files against the Pure DOS DAT")
		var set *puredos.Game
		if dat, err := puredos.Select(); err == nil && dat != nil {
			if es, err := puredos.DirEntries(source, 64<<20); err == nil {
				set = dat.Match(es)
			}
		}
		endSteps(nil)
		if set != nil {
			fmt.Fprintf(stdout, "Pure DOS DAT: %s\n", set.Name)
			year, _ = strconv.Atoi(set.Year)
			if !nameGiven {
				o.Name = set.Title()
				runlog.Decide("name", o.Name, "the Pure DOS DAT set the files match: "+set.Name)
			}
			doscSettings(&o, set.Name)
		}
	}
	if !*noIDs {
		chooseIDs(&o, year)
	}

	content := manifest.Template(o)

	// The generated manifest must itself be valid.
	if _, err := manifest.Parse([]byte(content), o.Name); err != nil {
		return err
	}

	path := filepath.Join(source, manifest.FileName)
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if *force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}

	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
		return err
	}

	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Created %s\n", path)
	return nil
}

// chooseIcon sets o.Icon to the icon platform.SuggestIcon finds, if any:
// one on a disc only if that disc is among o.Media, which [icon] media
// must name.
func chooseIcon(o *manifest.TemplateOptions, source string) {
	status.Step("Looking for the game's icon")
	progs, _ := platform.Scan(source)
	c := platform.SuggestIcon(source, o.Name, progs)
	status.Done()
	if c == nil {
		return
	}
	ic := &manifest.Icon{Path: c.Path, Index: c.Index}
	if c.Disc != "" {
		label := strings.TrimSuffix(path.Base(c.Disc), path.Ext(c.Disc))
		for _, m := range o.Media {
			if m.Label == label {
				ic.Media = m.ID
			}
		}
		if ic.Media == "" {
			return
		}
	}
	o.Icon, o.IconFrom = ic, c.From
	where := c.Path
	if c.Disc != "" {
		where = c.Disc + ":" + c.Path
	}
	fmt.Fprintf(stdout, "Icon: %s (%s)\n", where, c.From)
	runlog.Decide("icon", where, c.From)
}

// runBuild implements `doszer build <source> [<output.dosz>]`.
func runBuild(args []string) error {
	fs := newFlags("build")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	name := fs.String("name", "", "")
	oggQuality := fs.Int("ogg-quality", 0, "")
	strict := fs.Bool("strict", false, "")
	flatten := fs.Bool("flatten", false, "")
	embed := fs.Bool("embed", false, "")
	embedPrivate := fs.Bool("embed-private", false, "")
	systemDir := fs.String("system-dir", "", "")
	const help = `doszer build - build an archive from a source directory

Usage: doszer build [options] SOURCE [OUTPUT.dosz]

Options:
  -n, --dry-run           print the build plan without writing an archive
` + flagEmbed + flagFlatten + `      --name NAME         override the manifest's effective name
` + flagOggQuality + flagStrict + flagSystemDir + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 2); !ok {
		return err
	}

	cfg, err := config.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	opts := build.Options{
		SourceDir:  fs.Arg(0),
		Name:       *name,
		DryRun:     *dryRun,
		Strict:     *strict,
		Flatten:    *flatten,
		OggQuality: flagOr(fs, "ogg-quality", *oggQuality, cfg.Build.OggQuality),
		Embed:      embedOption(*embed, *embedPrivate, stringOr(*systemDir, cfg.Paths.System)),
		SystemDir:  stringOr(*systemDir, cfg.Paths.System),
	}
	if opts.SystemDir == "" {
		opts.SystemDir = config.FindSystemDir().Path
	}
	if fs.NArg() == 2 {
		opts.OutputPath = fs.Arg(1)
	}
	if opts.Provenance, err = provenance(); err != nil {
		return err
	}

	res, err := build.Run(opts)
	endSteps(err)
	if res != nil {
		printBuildPlan(res, opts.DryRun)
		recordBuild(res)
	}
	if err != nil {
		return err
	}

	warnMissingImage(&res.Manifest.Boot, opts.SystemDir)
	if opts.DryRun {
		fmt.Fprintf(stdout, "Dry run: would write %s (%d entries)\n", res.OutputPath, len(res.Entries))
	} else {
		fmt.Fprintf(stdout, "Built %s (%d entries)\n", res.OutputPath, len(res.Entries))
	}
	return nil
}

// embedOption is build's and repack's Embed from --embed and
// --embed-private (which implies --embed): nil when neither is given.
func embedOption(embed, private bool, systemDir string) *build.Embed {
	if !embed && !private {
		return nil
	}
	if systemDir == "" {
		systemDir = config.FindSystemDir().Path
	}
	return &build.Embed{SystemDir: systemDir, AllowPrivate: private}
}

// warnMissingImage warns, on one line, when the shell or OS image boot
// names isn't in the system directory here (configured, else found). It
// never fails anything: archives may be played on another machine. With
// no system directory here, it says nothing.
func warnMissingImage(b *manifest.Boot, systemDir string) {
	name, shell := b.OS, false
	if b.Shell != "" {
		name, shell = b.Shell, true
	}
	if name == "" {
		return
	}
	if systemDir == "" {
		systemDir = config.FindSystemDir().Path
	}
	if systemDir == "" {
		return
	}
	what := "boot.os"
	if shell {
		what = "boot.shell"
	}
	near := ""
	for _, f := range install.SystemFiles(systemDir) {
		if f.Shell != shell {
			continue
		}
		if f.Name == name {
			return
		}
		if strings.EqualFold(f.Name, name) {
			near = f.Name
		}
	}
	if near != "" {
		status.Printf(stderr, "[WARN] %s %q is %q in %s: DOSBox Pure matches names exactly\n", what, name, near, systemDir)
		return
	}
	status.Printf(stderr, "[WARN] %s %q isn't in %s (fine if the archive is played elsewhere)\n", what, name, systemDir)
}

// printBuildPlan reports what a build did or would do. Trim/flatten/rewrite
// details are --dry-run only; warnings print either way.
func printBuildPlan(res *build.Result, dryRun bool) {
	if dryRun {
		if len(res.Trimmed) > 0 {
			fmt.Fprintf(stdout, "Trim removes %d file(s):\n", len(res.Trimmed))
			for _, p := range res.Trimmed {
				fmt.Fprintf(stdout, "  - %s\n", p)
			}
		}

		if len(res.Moved) > 0 {
			fmt.Fprintf(stdout, "Flatten renames %d path(s):\n", len(res.Moved))
			for _, m := range res.Moved {
				fmt.Fprintf(stdout, "  %s -> %s\n", m.From, m.To)
			}
		}

		if res.LongNames > 0 {
			fmt.Fprintf(stdout, "Long names: %d file(s) renamed to 8.3 names for %s\n", res.LongNames, res.LongNamesRuntime)
		}

		for _, c := range res.Converted {
			fmt.Fprintf(stdout, "Media converts %s to:\n", c.Cue)
			for _, p := range c.Files {
				fmt.Fprintf(stdout, "  - %s\n", p)
			}
		}

		for i, rule := range res.Manifest.Layout.Rewrite {
			var files []string
			for _, h := range res.RewriteHits {
				if h.Rule == i {
					files = append(files, h.Path)
				}
			}
			if len(files) > 0 {
				fmt.Fprintf(stdout, "Rewrite %q -> %q changes %d file(s):\n", rule.From, rule.To, len(files))
				for _, p := range files {
					fmt.Fprintf(stdout, "  - %s\n", p)
				}
			}
		}

		if len(res.Suggestions) > 0 {
			fmt.Fprintln(stdout, "Suggested rewrite rules, for paths flatten changed:")
			for _, s := range res.Suggestions {
				fmt.Fprintln(stdout, s)
			}
		}

		for _, w := range res.BinaryReferences {
			fmt.Fprintf(stderr, "[WARN] %s\n", w)
		}
	}

	for _, w := range res.Warnings() {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}
}

// runVerify implements `doszer verify <file.dosz>`.
func runVerify(args []string) error {
	fs := newFlags("verify")
	all := fs.Bool("all", false, "")
	const help = `doszer verify - check archives against their manifests and the specification

Usage: doszer verify [options] FILE.dosz...
       doszer verify --all [DIR...]

Options:
      --all               check every .dosz and .dosp under DIR (default: the current directory)
` + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 0, 1<<20); !ok {
		return err
	}
	if !*all && fs.NArg() == 0 {
		fmt.Fprint(stderr, help)
		return errUsage
	}
	paths := fs.Args()
	if *all {
		dirs := paths
		if len(dirs) == 0 {
			dirs = []string{"."}
		}
		var err error
		if paths, err = findArchives(dirs); err != nil {
			return err
		}
		if len(paths) == 0 {
			return fmt.Errorf("no archives under %s", strings.Join(dirs, ", "))
		}
	}

	type result struct {
		File     string   `json:"file" yaml:"file" toml:"file"`
		OK       bool     `json:"ok" yaml:"ok" toml:"ok"`
		Errors   []string `json:"errors,omitempty" yaml:"errors,omitempty" toml:"errors,omitempty"`
		Warnings []string `json:"warnings,omitempty" yaml:"warnings,omitempty" toml:"warnings,omitempty"`
	}
	var results []result
	failed := 0
	for _, p := range paths {
		warnings, err := verify.Check(p)
		endSteps(err)
		r := result{File: p, OK: err == nil, Warnings: warnings}
		if err != nil {
			failed++
			r.Errors = errorLines(err)
		}
		results = append(results, r)
		if format.Structured() {
			continue
		}
		prefix := ""
		if len(paths) > 1 {
			prefix = p + ": "
		}
		for _, w := range warnings {
			status.Printf(stderr, "[WARN] %s%s\n", prefix, w)
		}
		if err != nil {
			if len(paths) == 1 {
				return err
			}
			logError(fmt.Errorf("%s: %w", p, err))
			continue
		}
		status.Printf(stdout, "%s conforms to the specification\n", p)
	}

	switch format {
	case output.CSV:
		rows := make([][]string, len(results))
		for i, r := range results {
			rows[i] = []string{r.File, strconv.FormatBool(r.OK), strings.Join(r.Errors, "; "), strings.Join(r.Warnings, "; ")}
		}
		if err := output.EncodeCSV(stdout, []string{"file", "ok", "errors", "warnings"}, rows); err != nil {
			return err
		}
	case output.JSON, output.YAML, output.TOML:
		if err := output.Encode(stdout, format, struct {
			Archives []result `json:"archives" yaml:"archives" toml:"archives"`
		}{results}); err != nil {
			return err
		}
	default:
		if len(paths) > 1 {
			fmt.Fprintf(stdout, "%d of %s conform\n", len(paths)-failed, plural(len(paths), "archive"))
		}
	}
	if failed > 0 {
		if format.Structured() || len(paths) > 1 {
			return errQuiet
		}
	}
	return nil
}

// runLint implements `doszer lint FILE...`.
func runLint(args []string) error {
	fs := newFlags("lint")
	all := fs.Bool("all", false, "")
	systemDir := fs.String("system-dir", "", "")
	const help = `doszer lint - warn about what makes archives worse without making them wrong

Usage: doszer lint [options] FILE...
       doszer lint --all [DIR...]

Options:
      --all               check every .dosz and .dosp under DIR (default: the current directory)
` + flagSystemDir + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 0, 1<<20); !ok {
		return err
	}
	if !*all && fs.NArg() == 0 {
		fmt.Fprint(stderr, help)
		return errUsage
	}
	paths := fs.Args()
	if *all {
		dirs := paths
		if len(dirs) == 0 {
			dirs = []string{"."}
		}
		var err error
		if paths, err = findArchives(dirs); err != nil {
			return err
		}
		if len(paths) == 0 {
			return fmt.Errorf("no archives under %s", strings.Join(dirs, ", "))
		}
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	sys := config.SystemDirOf(cfg, *systemDir).Path

	type result struct {
		File     string         `json:"file" yaml:"file" toml:"file"`
		Findings []lint.Finding `json:"findings" yaml:"findings" toml:"findings"`
	}
	var results []result
	found, clean := 0, 0
	for _, p := range paths {
		fds, err := lint.Check(p, sys)
		if err != nil {
			if len(paths) == 1 {
				return err
			}
			logError(err)
			continue
		}
		results = append(results, result{p, fds})
		found += len(fds)
		if len(fds) == 0 {
			clean++
		}
		if format.Structured() {
			continue
		}
		prefix := ""
		if len(paths) > 1 {
			prefix = p + ": "
		}
		for _, f := range fds {
			fmt.Fprintf(stdout, "%s%s [%s]\n", prefix, f.Message, f.Check)
		}
	}
	switch format {
	case output.CSV:
		var rows [][]string
		for _, r := range results {
			for _, f := range r.Findings {
				rows = append(rows, []string{r.File, f.Check, f.Message})
			}
		}
		return output.EncodeCSV(stdout, []string{"file", "check", "message"}, rows)
	case output.JSON, output.YAML, output.TOML:
		return output.Encode(stdout, format, struct {
			Archives []result `json:"archives" yaml:"archives" toml:"archives"`
		}{results})
	}
	fmt.Fprintf(stdout, "%d of %s clean, %s\n", clean, plural(len(results), "archive"), plural(found, "warning"))
	return nil
}

// findArchives returns every .dosz and .dosp file under dirs, sorted.
func findArchives(dirs []string) ([]string, error) {
	var out []string
	for _, dir := range dirs {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("%s: not a directory", dir)
		}
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ext := strings.ToLower(filepath.Ext(p)); !d.IsDir() && (ext == ".dosz" || ext == ".dosp") {
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

// errorLines splits an error joined with errors.Join into its errors.
func errorLines(err error) []string {
	var lines []string
	for _, l := range strings.Split(err.Error(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// plural is "1 thing" or "N things".
func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// runDump implements `doszer dump <dir>`.
func runDump(args []string) error {
	fs := newFlags("dump")
	drive := fs.String("drive", "", "")
	floppy := fs.String("floppy", "", "")
	dat := fs.String("dat", "", "")
	floppyDat := fs.String("floppy-dat", "", "")
	from := fs.String("from", "", "")
	offset := fs.Int("offset", 0, "")
	const help = `doszer dump - dump a CD or floppy disk into a source directory

Usage: doszer dump [options] DIR

Options:
      --dat FILE          datfile to verify against (default: build.redump_dat, else Redump's)
      --drive DRIVE       drive to read, e.g. E: or /dev/sg1 (default: first drive with a disc)
      --floppy DRIVE      floppy drive to read to an image, e.g. A: or /dev/fd0
      --floppy-dat FILE   datfile to identify floppy images by (default: build.floppy_dat)
      --from FILE         import a disc image (.cue, .iso, or a .zip of one), a floppy image (.img, .ima, .vfd, .imd, or a .zip of them) or a game's archive (.zip, or a .dosz without a valid manifest)
      --offset SAMPLES    --from: drive read offset the image's audio wasn't corrected for
` + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	dat2 := stringOr(*dat, cfg.Build.RedumpDAT)
	if *floppy != "" {
		if *drive != "" || *from != "" || *offset != 0 {
			return errors.New("--floppy excludes --drive, --from and --offset")
		}
		return dumpFloppy(*floppy, fs.Arg(0), stringOr(*floppyDat, cfg.Build.FloppyDAT))
	}
	if *from != "" {
		if *drive != "" {
			return errors.New("--from and --drive exclude each other")
		}
		if dump.IsArchive(*from) {
			kind, err := dump.ArchiveKind(*from)
			if err != nil {
				return err
			}
			switch kind {
			case dump.ArchiveDoszer:
				return fmt.Errorf("%s: %w (doszer repack)", *from, dump.ErrDoszerArchive)
			case dump.ArchiveFloppy:
				status.Step("Copying the floppy images")
				res, err := dump.ImportFloppies(*from, fs.Arg(0))
				endSteps(err)
				for _, r := range res {
					reportFloppy(*from, r, stringOr(*floppyDat, cfg.Build.FloppyDAT))
				}
				return err
			case dump.ArchiveFiles:
				status.Step("Extracting the game's files")
				n, err := dump.ImportArchive(*from, fs.Arg(0))
				endSteps(err)
				if err != nil {
					return err
				}
				runlog.Update(func(r *runlog.Report) { r.Dump = &runlog.Dump{From: *from} })
				fmt.Fprintf(stdout, "Extracted %s from %s\n", plural(n, "file"), filepath.Base(*from))
				return nil
			}
		}
		status.Step("Copying the image's tracks")
		if dump.IsDiskImage(*from) {
			res, err := dump.ImportDisk(*from, fs.Arg(0))
			endSteps(err)
			if err != nil {
				return err
			}
			reportFloppy(*from, res, stringOr(*floppyDat, cfg.Build.FloppyDAT))
			return nil
		}
		res, err := dump.Import(*from, fs.Arg(0), *offset)
		endSteps(err)
		if err != nil {
			return err
		}
		dumpRecord = &runlog.Dump{From: *from, Cue: res.Cue}
		if res.Reused {
			fmt.Fprintf(stdout, "Already imported: %s\n", res.Cue)
		} else {
			fmt.Fprintf(stdout, "Imported %s (%d track file(s))\n", res.Cue, len(res.Tracks))
		}
		return verifyImage(res.Cue, 0, dat2, false)
	}
	if *offset != 0 {
		return errors.New("--offset needs --from")
	}
	res, err := dump.Run(dump.Options{Dir: fs.Arg(0), Drive: *drive})
	if res != nil {
		dumpRecord = &runlog.Dump{Drive: *drive, Cue: res.Cue, Log: res.Log, Errors: res.Errors}
		runlog.Update(func(r *runlog.Report) { r.Dump = dumpRecord })
		if res.Log != "" {
			fmt.Fprintf(stderr, "redumper log: %s\n", res.Log)
			runlog.AttachFile("redumper.log", res.Log)
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Dumped %s (%d track file(s))\n", res.Cue, len(res.Tracks))
	for _, e := range res.Errors {
		fmt.Fprintf(stderr, "[WARN] redumper: %s (left as read: zeros)\n", e)
	}
	return verifyImage(res.Cue, 0, dat2, len(res.Errors) > 0)
}

// dumpFloppy reads the disk in a floppy drive to an image in dir.
func dumpFloppy(drive, dir, datPath string) error {
	status.Step("Reading the floppy disk")
	res, err := dump.Floppy(drive, dir)
	endSteps(err)
	if res != nil {
		var bad []string
		for _, s := range res.Bad {
			bad = append(bad, fmt.Sprintf("sector %d unreadable", s))
		}
		runlog.Update(func(r *runlog.Report) {
			r.Dump = &runlog.Dump{Drive: drive, Cue: res.Image, Errors: bad}
		})
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Dumped %s (%s, SHA-1 %s)\n", res.Image, size(res.Size), res.SHA1)
	rec := &runlog.Dump{Drive: drive, Cue: res.Image}
	runlog.Update(func(r *runlog.Report) {
		if r.Dump != nil {
			rec = r.Dump
		}
	})
	identifyFloppy(rec, res.SHA1, datPath)
	if n := len(res.Bad); n > 0 {
		fmt.Fprintf(stderr, "[WARN] %s unreadable, left as zeros: %s\n", plural(n, "sector"), sectorList(res.Bad))
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}
	return nil
}

// sectorList names sectors, runs of them as ranges: "3, 19-21".
func sectorList(s []int64) string {
	var parts []string
	for i := 0; i < len(s); {
		j := i
		for j+1 < len(s) && s[j+1] == s[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", s[i], s[j]))
		} else {
			parts = append(parts, fmt.Sprint(s[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// dumpRecord is the dump being recorded, which verifyTracks completes
// with the Redump comparison; nil outside dump.
var dumpRecord *runlog.Dump

// verifyImage reports whether a disc image's tracks, in Redump's layout
// (redump.OpenImage, correcting offset), match a Redump disc.
func verifyImage(cuePath string, offset int, dat string, readErrors bool) error {
	return verifyTracks(func() ([]redump.Track, error) {
		img, err := redump.OpenImage(cuePath, offset)
		if err != nil {
			return nil, err
		}
		defer img.Close()
		return img.Hash()
	}, dat, readErrors)
}

// reportFloppy prints and records an imported floppy image: reused or
// imported, its datfile match, sectors not imaged, read errors and
// deleted marks.
func reportFloppy(from string, res *dump.DiskResult, dat string) {
	rec := &runlog.Dump{From: from, Cue: res.Image}
	for _, s := range res.Bad {
		rec.Errors = append(rec.Errors, fmt.Sprintf("sector %d not imaged", s))
	}
	runlog.Update(func(r *runlog.Report) { r.Dump = rec })
	if res.Reused {
		fmt.Fprintf(stdout, "Already imported: %s\n", res.Image)
	} else {
		fmt.Fprintf(stdout, "Imported %s\n", res.Image)
	}
	if sum, err := fileSHA1(res.Image); err == nil {
		identifyFloppy(rec, sum, dat)
	}
	if n := len(res.Bad); n > 0 {
		fmt.Fprintf(stderr, "[WARN] %s not imaged, left as zeros: %s\n", plural(n, "sector"), sectorList(res.Bad))
	}
	if n := len(res.Errors); n > 0 {
		fmt.Fprintf(stderr, "[WARN] %s imaged with a read error: %s\n", plural(n, "sector"), sectorList(res.Errors))
	}
	if n := len(res.Deleted); n > 0 {
		fmt.Fprintf(stderr, "[WARN] %s marked deleted (copy protection?): %s\n", plural(n, "sector"), sectorList(res.Deleted))
	}
}

// verifyArchive checks the disc images in an archive against Redump: data
// tracks rebuilt as raw Mode 1 sectors, WAV audio as it is, a PREGAP's
// silence as zeros (redump.ArchiveImages).
func verifyArchive(p, dat string) error {
	images, skipped, closeAll, err := redump.ArchiveImages(p)
	if err != nil {
		return err
	}
	defer closeAll()
	for _, s := range skipped {
		fmt.Fprintf(stderr, "[WARN] %s: %s\n", filepath.Base(p), s)
	}
	if len(images) == 0 && len(skipped) == 0 {
		fmt.Fprintf(stdout, "%s: no disc images\n", filepath.Base(p))
	}
	for _, img := range images {
		fmt.Fprintf(stdout, "%s: %s\n", filepath.Base(p), img.Cue)
		if err := verifyTracks(img.Hash, dat, false); err != nil {
			return err
		}
	}
	return nil
}

// verifyTracks reports whether a dump's tracks match a Redump disc. A
// dump that doesn't is reported, not an error: it may be a disc nobody
// has submitted yet.
func verifyTracks(hash func() ([]redump.Track, error), dat string, readErrors bool) error {
	status.Step("Checking the dump against Redump")
	sel, err := redump.Select(dat)
	if err != nil {
		endSteps(err)
		return err
	}
	tracks, err := hash()
	endSteps(err)
	if err != nil {
		return err
	}
	if sel.Note != "" {
		fmt.Fprintf(stderr, "[WARN] %s\n", sel.Note)
	}
	src := fmt.Sprintf("%s Redump %s datfile %s", sel.Source, sel.DB.Name, sel.DB.Version)
	m, err := sel.DB.Match(tracks)
	if err == nil || errors.Is(err, redump.ErrNoMatch) {
		recordDump(dumpRecord, tracks, sel, m)
	}
	switch {
	case errors.Is(err, redump.ErrNoMatch):
		fmt.Fprintf(stdout, "Not verified: no track matches a Redump disc (%s): a bad dump, or a disc not in Redump yet\n", src)
	case err != nil:
		return err
	case m.Verified:
		fmt.Fprintf(stdout, "Verified: every track matches Redump's %q (%s)\n  %s\n", m.Disc.Name, src, m.Link)
	default:
		var differ []string
		for _, i := range m.Differ {
			differ = append(differ, filepath.Base(tracks[i].Path))
		}
		fmt.Fprintf(stdout, "Not verified: closest Redump disc %q matches %d of its %d track(s) (%s)\n  %s\n", m.Disc.Name, m.Matching, len(m.Disc.Tracks), src, m.Link)
		if len(differ) > 0 {
			fmt.Fprintf(stdout, "  differing: %s\n", strings.Join(differ, ", "))
		}
		if readErrors {
			fmt.Fprintln(stdout, "  the drive couldn't read some samples (see the warnings above), which likely explains it")
		}
	}
	return nil
}

// runRedump implements `doszer redump [SHA1|FILE...]`.
func runRedump(args []string) error {
	fs := newFlags("redump")
	dat := fs.String("dat", "", "")
	update := fs.Bool("update", false, "")
	offset := fs.Int("offset", 0, "")
	const help = `doszer redump - show the Redump datfile in use, or check tracks against it

Usage: doszer redump [options] [SHA1|FILE|IMAGE|FILE.dosz...]

Options:
      --dat FILE          datfile to use (default: build.redump_dat, else Redump's)
      --offset SAMPLES    drive read offset a CUE image's audio wasn't corrected for
      --update            fetch Redump's current datfile now
` + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 0, 1<<20); !ok {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	external := stringOr(*dat, cfg.Build.RedumpDAT)
	if *update {
		status.Step("Fetching Redump's datfile")
		db, err := redump.Update()
		endSteps(err)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Cached Redump datfile %s (%d discs)\n", db.Version, len(db.Discs))
	}
	if fs.NArg() == 0 {
		return redumpStatus(external)
	}

	var shas, files, cues, archives []string
	for _, a := range fs.Args() {
		switch {
		case len(a) == 40 && isHex(a):
			shas = append(shas, a)
		case strings.EqualFold(filepath.Ext(a), ".cue"), strings.EqualFold(filepath.Ext(a), ".zip"):
			cues = append(cues, a)
		case strings.EqualFold(filepath.Ext(a), ".dosz"):
			archives = append(archives, a)
		default:
			files = append(files, a)
		}
	}
	if len(shas) > 0 {
		sel, err := redump.Select(external)
		if err != nil {
			return err
		}
		for _, s := range shas {
			hits := sel.DB.Lookup(s)
			if len(hits) == 0 {
				fmt.Fprintf(stdout, "%s: not in Redump\n", s)
			}
			for _, h := range hits {
				fmt.Fprintf(stdout, "%s: %s, track %d (%d bytes)\n", s, h.Disc, h.Track, h.Size)
			}
		}
	}
	for _, c := range cues {
		if err := verifyImage(c, *offset, external, false); err != nil {
			return err
		}
	}
	for _, a := range archives {
		if err := verifyArchive(a, external); err != nil {
			return err
		}
	}
	if len(files) > 0 {
		return verifyTracks(func() ([]redump.Track, error) { return redump.HashTracks(files) }, external, false)
	}
	return nil
}

func redumpStatus(external string) error {
	emb, err := redump.Embedded()
	if err != nil {
		return err
	}
	if emb != nil {
		fmt.Fprintf(stdout, "Embedded: Redump datfile %s (%d discs)\n", emb.Version, len(emb.Discs))
	} else {
		fmt.Fprintln(stdout, "Embedded: none (built without one: make dat)")
	}
	cached, checked, err := redump.Cached()
	switch {
	case err != nil:
		fmt.Fprintf(stdout, "Cached:   unreadable (%v)\n", err)
	case cached != nil:
		fmt.Fprintf(stdout, "Cached:   Redump datfile %s (%d discs), last fetched or checked %s\n", cached.Version, len(cached.Discs), checked.Format("2006-01-02 15:04"))
	default:
		fmt.Fprintln(stdout, "Cached:   none yet (fetched on the first dump, or with --update)")
	}
	if external != "" {
		fmt.Fprintf(stdout, "External: %s\n", external)
	}
	cur, err := redump.Current(external)
	if err != nil {
		return err
	}
	if cur == nil {
		fmt.Fprintln(stdout, "In use:   none")
	} else {
		fmt.Fprintf(stdout, "In use:   %s (Redump datfile %s)\n", cur.Source, cur.DB.Version)
	}
	return nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// runInstall implements `doszer install <source>`.
func runInstall(args []string) error {
	fs := newFlags("install")
	content := fs.String("content", "", "")
	dir := fs.String("dir", "", "")
	drive := fs.String("drive", "", "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	expectFrom := fs.String("expect-from", "", "")
	force := fs.BoolP("force", "f", false, "")
	from := fs.String("from", "", "")
	keep := fs.Bool("keep", false, "")
	osImage := fs.String("os", "", "")
	parent := fs.String("parent", "", "")
	saveDir := fs.String("save-dir", "", "")
	shots := fs.String("shots", "", "")
	systemDir := fs.String("system-dir", "", "")
	template := fs.String("template", "", "")
	const help = `doszer install - run an installer and extract the result into a source

Usage: doszer install [options] SOURCE

Options:
      --content FILE      archive a --from save was made over
      --dir PATH          folder to extract, relative to the drive root
      --drive LETTER      OS image session: drive to extract from, c or d (default: d, else c if d is unchanged)
  -n, --dry-run           report without writing
      --expect-from FILE  archive whose files an unattended result must reproduce (fails if not)
  -f, --force             overwrite differing files in the source
      --from FILE         extract from this .sav, .pure.zip, .vhd or .img instead
      --keep              keep the session's save files
      --os PATH           OS image to boot instead of boot.os (default: install.os, else boot.os)
      --parent FILE       built archive of boot.parent (default: found in the ROM folders)
` + flagSaveDir + `      --shots DIR         save a screenshot every 2 s of an unattended install
` + flagSystemDir + `      --template FILE     pristine image to compare a --from image against
` + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}

	cfg, err := config.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	opts := install.Options{
		Source:     fs.Arg(0),
		SystemDir:  stringOr(*systemDir, cfg.Paths.System),
		SaveDir:    stringOr(*saveDir, cfg.Paths.Saves),
		Dir:        *dir,
		Drive:      *drive,
		OS:         *osImage,
		Parent:     *parent,
		ParentDirs: config.DirPaths(config.LibraryDirs(cfg.Layout, config.ROMDirsOf(cfg, ""))),
		InstallOS:  cfg.Install.OS,
		Force:      *force,
		DryRun:     *dryRun,
		Keep:       *keep,
		ShotDir:    *shots,

		ExpectFrom: *expectFrom,
		From:       *from,
		Content:    *content,
		Template:   *template,
		Templates:  cfg.Install.Templates,
	}

	if opts.From == "" {
		fmt.Fprintln(stderr, windowHelp)
		if m, err := manifest.Load(opts.Source); err == nil {
			if m.Install != nil && len(m.Install.Step) > 0 {
				fmt.Fprintf(stderr, "Installer: %s\n", m.Install.Step[0].Exec)
			} else if prog, disc := install.Installer(opts.Source, m); disc != "" {
				fmt.Fprintf(stderr, "Installer: %s (%s)\n", prog, disc)
			} else if prog != "" {
				fmt.Fprintf(stderr, "Installer: %s\n", prog)
			}
		}
	}
	rep, err := install.Run(opts)
	endSteps(err)
	if rep != nil {
		printInstallReport(rep, opts.DryRun)
		recordInstall(rep, opts)
		if r := rep.Retry; r != nil {
			cmd := "doszer install --from " + shellQuote(r.From)
			if r.Content != "" {
				cmd += " --content " + shellQuote(r.Content)
			}
			fmt.Fprintf(stdout, "To extract one: %s --dir FOLDER %s\n", cmd, shellQuote(opts.Source))
		}
		if err := writeInstallResult(rep); err != nil {
			return err
		}
	}
	return err
}

// writeInstallResult writes rep's Retry to install.ResultEnv's file, for
// the window.
func writeInstallResult(rep *install.Report) error {
	p := os.Getenv(install.ResultEnv)
	if p == "" || rep.Retry == nil {
		return nil
	}
	data, err := json.Marshal(rep.Retry)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// shellQuote quotes s for a command line if it needs it.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t'\"$`\\&|;<>()*?[]#~!") {
		return s
	}
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// runVersion implements `doszer version`.
func runVersion(args []string) error {
	fs := newFlags("version")
	const help = `doszer version - show the versions of doszer and the programs it embeds

Usage: doszer version

Options:
` + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 0, 0); !ok {
		return err
	}
	if format.Structured() {
		type program struct {
			Name     string `json:"name" yaml:"name" toml:"name"`
			Version  string `json:"version,omitempty" yaml:"version,omitempty" toml:"version,omitempty"`
			URL      string `json:"url" yaml:"url" toml:"url"`
			Embedded bool   `json:"embedded" yaml:"embedded" toml:"embedded"`
		}
		progs := []program{{"doszer", version, homepage, true}}
		for _, p := range builtin.Programs() {
			progs = append(progs, program{p.Name, p.Version, p.URL, p.Embedded})
		}
		if format == output.CSV {
			rows := make([][]string, len(progs))
			for i, p := range progs {
				rows[i] = []string{p.Name, p.Version, p.URL, strconv.FormatBool(p.Embedded)}
			}
			return output.EncodeCSV(stdout, []string{"name", "version", "url", "embedded"}, rows)
		}
		return output.Encode(stdout, format, struct {
			Programs []program `json:"programs" yaml:"programs" toml:"programs"`
		}{progs})
	}
	fmt.Fprintln(stdout, "doszer", version)
	for _, p := range builtin.Programs() {
		v := p.Version
		if !p.Embedded {
			v = "not embedded"
		} else if v == "" {
			v = "unknown version"
		}
		fmt.Fprintf(stdout, "  %-12s %-16s %s\n", p.Name, v, p.URL)
	}
	return nil
}

// windowHelp is printed when DOSBox Pure's window opens.
const windowHelp = "Click the window to capture the mouse, Ctrl+F10 releases it. Alt+Pause: pause, Alt+Enter: fullscreen, hold Alt+F12: fast-forward, Ctrl+F5: screenshot, Ctrl+F4: next disc, Ctrl+F7: keep a save state."

// runRun implements `doszer run <archive.dosz>`.
func runRun(args []string) error {
	fs := newFlags("run")
	options := fs.StringArray("option", nil, "")
	saveDir := fs.String("save-dir", "", "")
	fresh := fs.Bool("no-saves", false, "")
	systemDir := fs.String("system-dir", "", "")
	shell := fs.String("shell", "", "")
	osName := fs.String("os", "", "")
	with := fs.String("with", "", "")
	dropOut := fs.String("drop-out", "", "")
	state := fs.String("state", "", "")
	traced := fs.Bool("trace", false, "")
	fs.MarkHidden("with")
	fs.MarkHidden("drop-out")
	const help = `doszer run - play an archive in DOSBox Pure

Usage: doszer run [options] ARCHIVE.dosz
       doszer run [options] --shell NAME | --os NAME

Options:
      --no-saves          play without saves: none read, none kept
      --option KEY=VALUE  DOSBox Pure core option for this session (repeatable)
      --os NAME           boot the OS image NAME from the system directory, with no game
      --save-dir DIR      DOSBox Pure save directory (default: paths.saves, else ./saves, else RetroDECK's)
      --shell NAME        boot the shell NAME from the system directory, with no game
      --state FILE        resume a save state kept in a run's folder
      --trace             trace runtime calls, saves not kept; the summary goes to the run's folder
` + flagSystemDir + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 0, 1); !ok {
		return err
	}
	if (*shell != "" || *osName != "") == (fs.NArg() == 1) || (*shell != "" && *osName != "") {
		fmt.Fprint(stderr, help)
		return errUsage
	}
	opts := map[string]string{}
	for _, o := range *options {
		k, v, ok := strings.Cut(o, "=")
		if !ok || k == "" {
			return fmt.Errorf("--option %s: want KEY=VALUE", o)
		}
		opts[k] = v
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	fmt.Fprintln(stderr, windowHelp)
	if *shell != "" || *osName != "" {
		kind, name := "shell", *shell
		if *osName != "" {
			kind, name = "os", *osName
		}
		if *fresh || *saveDir != "" {
			return errors.New("--shell and --os: saves are always temporary")
		}
		if *state != "" {
			return errors.New("--state: an archive's states only")
		}
		fmt.Fprintln(stderr, "Drop an archive or disc image on the window to look at it in the guest: its own startup is skipped.")
		status.Step("Booting %s %s", kind, name)
		err := runRuntime(kind, name, stringOr(*systemDir, cfg.Paths.System), opts, *with, *dropOut)
		endSteps(err)
		return err
	}
	status.Step("Playing %s", filepath.Base(fs.Arg(0)))
	if *fresh && *saveDir != "" {
		return errors.New("--no-saves and --save-dir: choose one")
	}
	if *traced {
		if *saveDir != "" || *state != "" {
			return errors.New("--trace: saves and states are not kept, so --save-dir and --state don't apply")
		}
		return runTraced(fs.Arg(0), stringOr(*systemDir, cfg.Paths.System), opts)
	}
	env, err := install.Play(fs.Arg(0), stringOr(*systemDir, cfg.Paths.System), stringOr(*saveDir, cfg.Paths.Saves), *fresh, opts, *state)
	endSteps(err)
	if err == nil {
		if *fresh {
			fmt.Fprintln(stdout, "Saves: none read or kept (--no-saves)")
		} else if env.Temporary {
			fmt.Fprintln(stdout, "Saves: none kept (doszer isn't set up: run doszer gui, or doszer config init)")
		} else {
			fmt.Fprintf(stdout, "Saves: %s\n", env.SaveDir)
		}
	}
	return err
}

// runTraced plays archive in the window with call tracing on, from a
// temporary copy and temporary saves, and keeps the trace in the run's
// folder (the current directory when none is recorded).
func runTraced(archive, systemDir string, opts map[string]string) error {
	tmp, err := os.MkdirTemp("", "doszer-trace-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	name := strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
	copyPath := filepath.Join(tmp, name+".dosz")
	status.Step("Turning the tracer on")
	cork, err := trace.Instrument(archive, copyPath, trace.Seconds, "", nil)
	if err != nil {
		return fmt.Errorf("%s: %w", archive, err)
	}
	opts = maps.Clone(opts)
	if opts == nil {
		opts = map[string]string{}
	}
	opts["trace"] = "true"
	saves := filepath.Join(tmp, "saves")
	if _, err := install.Play(copyPath, systemDir, saves, false, opts, ""); err != nil {
		endSteps(err)
		return err
	}
	endSteps(nil)
	dir := stringOr(runlog.Dir(), ".")
	var data []byte
	if cork {
		if data, err = trace.Read(saves, name); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "CORK-TRACE.TXT"), data, 0o644); err != nil {
			return err
		}
	}
	core, _ := os.ReadFile(filepath.Join(dir, "core.log"))
	out := filepath.Join(dir, trace.File)
	if err := os.WriteFile(out, []byte(trace.Summary(data, string(core))), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Trace: %s\n", out)
	return nil
}

// runTrace implements `doszer trace`.
func runTrace(args []string) error {
	fs := newFlags("trace")
	systemDir := fs.String("system-dir", "", "")
	frames := fs.Int("frames", 3600, "")
	seconds := fs.Int("seconds", trace.Seconds, "")
	raw := fs.String("raw", "", "")
	shot := fs.String("shot", "", "")
	shotDir := fs.String("shot-dir", ".", "")
	input := fs.String("input", "", "")
	const help = `doszer trace - run a game with call tracing on and summarise what it did

Usage: doszer trace [options] ARCHIVE.dosz

Options:
      --frames N          frames to run, 60 a second (default 3600)
      --seconds N         Cork's watchdog limit (default 25)
      --raw FILE          also write Cork's whole trace to FILE
      --shot LIST         save screenshots at present numbers, e.g. 10,200,e (e: at exit)
      --shot-dir DIR      where to write the shot PNGs (default .)
      --input FILE        script the mouse from FILE (lines "MS X Y B"), injected as C:\CORK.INP
` + flagSystemDir + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	shots, err := trace.ParseShots(*shot)
	if err != nil {
		return err
	}
	inp, err := trace.ReadInput(*input)
	if err != nil {
		return err
	}
	status.Step("Tracing %s", filepath.Base(fs.Arg(0)))
	data, written, coreLog, err := trace.Headless(fs.Arg(0), stringOr(*systemDir, cfg.Paths.System), *frames, *seconds, shots, *shotDir, inp)
	endSteps(err)
	if err != nil {
		if coreLog != "" {
			fmt.Fprint(stderr, tailLines(coreLog, 10))
		}
		return fmt.Errorf("%s: %w", fs.Arg(0), err)
	}
	if *raw != "" {
		if err := os.WriteFile(*raw, data, 0o644); err != nil {
			return err
		}
	}
	for _, p := range written {
		fmt.Fprintf(stdout, "Shot: %s\n", p)
	}
	_, err = fmt.Fprint(stdout, trace.Summary(data, coreLog))
	return err
}

// tailLines is the last n lines of s.
func tailLines(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n") + "\n"
}

// runRuntime boots a shell or OS image. A file dropped on its window ends
// the session; the next one runs in a new doszer process, since DOSBox
// Pure can't be loaded twice in one. A child (--drop-out FILE) runs one
// session and leaves the dropped path in FILE.
func runRuntime(kind, name, systemDir string, opts map[string]string, with, dropOut string) error {
	_, dropped, err := install.PlayRuntime(kind, name, systemDir, opts, with)
	if err != nil || dropped == "" {
		return err
	}
	if dropOut != "" {
		return os.WriteFile(dropOut, []byte(dropped), 0o600)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for dropped != "" {
		tmp, err := os.CreateTemp("", "doszer-drop-")
		if err != nil {
			return err
		}
		tmp.Close()
		args := []string{"run", "--" + kind, name, "--with", dropped, "--drop-out", tmp.Name()}
		if systemDir != "" {
			args = append(args, "--system-dir", systemDir)
		}
		for k, v := range opts {
			args = append(args, "--option", k+"="+v)
		}
		cmd := exec.Command(exe, args...)
		cmd.Stdout, cmd.Stderr = runlog.Stdout, runlog.Stderr
		err = cmd.Run()
		out, _ := os.ReadFile(tmp.Name())
		os.Remove(tmp.Name())
		if err != nil {
			return err
		}
		dropped = string(out)
	}
	return nil
}

func stringOr(flagValue, configured string) string {
	if flagValue != "" {
		return flagValue
	}
	return configured
}

// printInstallReport summarizes what install found and extracted.
func printInstallReport(rep *install.Report, dryRun bool) {
	for _, p := range rep.Skipped {
		fmt.Fprintf(stderr, "[WARN] %s: left out of the install session\n", p)
	}
	if len(rep.Changes) > 0 {
		if rep.Detected {
			fmt.Fprintf(stdout, "D: is unchanged: the setup installed to C:\n")
		}
		fmt.Fprintf(stdout, "%s %d file(s) changed\n", rep.Drive, len(rep.Changes))
	} else if rep.Drive != "" {
		fmt.Fprintf(stdout, "No files changed on %s (a file saved with the same content doesn't count): nothing to extract.\n", rep.Drive)
		fmt.Fprintln(stdout, "A game that comes installed needs no install: build it as it is.")
	}
	if rep.Hash != "" {
		fmt.Fprintf(stdout, "install.expect = %q\n", rep.Hash)
	}
	if rep.Verdict != "" {
		fmt.Fprintf(stdout, "MATCH: %s\n", rep.Verdict)
	}
	if x := rep.Extracted; x != nil {
		verb := "Extracted"
		if dryRun {
			verb = "Would extract"
		}
		fmt.Fprintf(stdout, "%s %d file(s) from %s\\%s", verb, len(x.Written), rep.Drive, strings.ReplaceAll(rep.Dir, "/", "\\"))
		if len(x.Unchanged) > 0 {
			fmt.Fprintf(stdout, " (%d already identical)", len(x.Unchanged))
		}
		fmt.Fprintln(stdout)
		if dryRun {
			for _, p := range x.Written {
				fmt.Fprintf(stdout, "  + %s\n", p)
			}
		}
	}
	var outside []install.Change
	for _, c := range rep.Changes {
		if rep.Extracted != nil && (c.Kind == install.Deleted || !inDir(c.Path, rep.Dir)) {
			outside = append(outside, c)
		}
	}
	if len(outside) > 0 {
		fmt.Fprintf(stdout, "Other changes on %s (not extracted):\n", rep.Drive)
		for _, c := range outside {
			fmt.Fprintf(stdout, "  %-8s %s\n", c.Kind, c.Path)
		}
	}
	if len(rep.Other) > 0 {
		fmt.Fprintf(stdout, "C: (OS image, not extracted): %d file(s) changed\n", len(rep.Other))
		for _, c := range rep.Other {
			fmt.Fprintf(stdout, "  %-8s %s\n", c.Kind, c.Path)
		}
	}
	if len(rep.Programs) > 0 {
		fmt.Fprintln(stdout, "Programs installed:")
		for _, p := range rep.Programs {
			fmt.Fprintf(stdout, "  %s\n", p)
		}
		switch {
		case rep.Exec != "" && dryRun:
			fmt.Fprintf(stdout, "Would set boot.exec = '%s'\n", rep.Exec)
		case rep.Exec != "":
			fmt.Fprintf(stdout, "Set boot.exec = '%s' in %s\n", rep.Exec, manifest.FileName)
		}
	}
	if len(rep.DLLs) > 0 {
		verb := "Copied"
		if dryRun {
			verb = "Would copy"
		}
		fmt.Fprintf(stdout, "%s %d DLL(s) the game imports from Windows' folders beside it:\n", verb, len(rep.DLLs))
		for _, d := range rep.DLLs {
			fmt.Fprintf(stdout, "  %s (from %s)\n", d.To, install.DOSPath("C:", d.From))
		}
	}
	if rep.Registry != "" {
		verb := "Wrote"
		if dryRun {
			verb = "Would write"
		}
		fmt.Fprintf(stdout, "%s %d registry value(s) the installer added to %s\n", verb, rep.RegistryValues, rep.Registry)
		fmt.Fprintf(stdout, "To restore them at startup, WINDOWS.BAT needs: START /W C:\\WINDOWS\\REGEDIT.EXE /S %s\n", rep.Registry)
	}
	for _, p := range rep.Kept {
		fmt.Fprintf(stdout, "Save file kept: %s\n", p)
	}
}

func inDir(p, dir string) bool {
	p, dir = strings.ToLower(p), strings.ToLower(dir)
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}

// runRepack implements `doszer repack <input.dosz> [<output.dosz>]`.
func runRepack(args []string) error {
	fs := newFlags("repack")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	manifestPath := fs.String("manifest", "", "")
	oggQuality := fs.Int("ogg-quality", 0, "")
	strict := fs.Bool("strict", false, "")
	add := fs.StringArray("add", nil, "")
	flatten := fs.Bool("flatten", false, "")
	embed := fs.Bool("embed", false, "")
	embedPrivate := fs.Bool("embed-private", false, "")
	systemDir := fs.String("system-dir", "", "")
	unembed := fs.Bool("unembed", false, "")
	shell := fs.String("shell", "", "")
	remove := fs.StringArray("remove", nil, "")
	const help = `doszer repack - rebuild an archive from its embedded manifest

Usage: doszer repack [options] INPUT.dosz [OUTPUT.dosz]

Options:
      --add PATH=FILE     add FILE to the archive as PATH, replacing any (repeatable)
  -n, --dry-run           print the rebuild plan without writing an archive
` + flagEmbed + flagFlatten + `      --manifest FILE     use this manifest instead of the archive's embedded one
` + flagOggQuality + `      --remove PATH       leave out a file or folder of the archive (repeatable)
      --shell NAME        use this shell instead of the runtime the archive contains
` + flagStrict + flagSystemDir + `      --unembed           take out the runtime the archive contains, naming its shell
` + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 2); !ok {
		return err
	}

	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	opts := repack.Options{
		InputPath:    fs.Arg(0),
		DryRun:       *dryRun,
		Strict:       *strict,
		ManifestPath: *manifestPath,
		Flatten:      *flatten,
		OggQuality:   flagOr(fs, "ogg-quality", *oggQuality, cfg.Build.OggQuality),
		Embed:        embedOption(*embed, *embedPrivate, stringOr(*systemDir, cfg.Paths.System)),
		SystemDir:    stringOr(stringOr(*systemDir, cfg.Paths.System), config.FindSystemDir().Path),
		Unembed:      *unembed,
		Remove:       *remove,
		Shell:        strings.TrimSuffix(strings.ReplaceAll(*shell, `\`, "/"), ".dosz"),
	}
	for _, a := range *add {
		p, f, ok := strings.Cut(a, "=")
		if !ok || p == "" || f == "" {
			return fmt.Errorf("--add %s: want PATH=FILE", a)
		}
		if opts.Add == nil {
			opts.Add = map[string]string{}
		}
		opts.Add[strings.ReplaceAll(p, `\`, "/")] = f
	}
	if fs.NArg() == 2 {
		opts.OutputPath = fs.Arg(1)
	}
	if opts.Provenance, err = provenance(); err != nil {
		return err
	}

	res, err := repack.Run(opts)
	endSteps(err)
	if res != nil {
		printBuildPlan(res, opts.DryRun)
		recordBuild(res)
	}
	if err != nil {
		return err
	}

	warnMissingImage(&res.Manifest.Boot, stringOr(*systemDir, cfg.Paths.System))
	if opts.DryRun {
		fmt.Fprintf(stdout, "Dry run: would write %s (%d entries)\n", res.OutputPath, len(res.Entries))
	} else {
		fmt.Fprintf(stdout, "Repacked %s (%d entries)\n", res.OutputPath, len(res.Entries))
	}
	return nil
}

// flagOr returns the flag's value if it was given on the command line,
// else the configured value: flags are configuration's highest layer.
func flagOr(fs *pflag.FlagSet, name string, flagValue, configured int) int {
	if fs.Changed(name) {
		return flagValue
	}
	return configured
}

// runCork implements `doszer cork`.
func runCork(args []string) error {
	fs := newFlags("cork")
	check := fs.BoolP("check", "c", false, "")
	systemDir := fs.String("system-dir", "", "")
	const help = `doszer cork - install or update the Cork runtime from its latest release

Usage: doszer cork [options]

Options:
  -c, --check             show the installed and the latest version; change nothing
` + flagSystemDir + flagHelp
	if ok, err := parse(fs, args, help, 0, 0); !ok {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	dir := config.SystemDirOf(cfg, *systemDir).Path
	if dir == "" {
		return errors.New("no system directory: use --system-dir or set paths.system")
	}
	path, found := corkget.Find(dir)
	have := ""
	if found {
		if have, err = corkget.Installed(path); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	status.Step("Looking for the latest Cork")
	c := corkget.Client()
	rel, err := corkget.Latest(c)
	endSteps(err)
	if err != nil {
		return err
	}
	switch {
	case found && !corkget.Newer(have, rel.Tag):
		fmt.Fprintf(stdout, "Cork %s is up to date (latest %s)\n", have, rel.Tag)
		return nil
	case *check && found:
		fmt.Fprintf(stdout, "Cork %s installed, %s available\n", have, rel.Tag)
		return nil
	case *check:
		fmt.Fprintf(stdout, "Cork is not installed, %s available\n", rel.Tag)
		return nil
	}
	status.Step("Downloading Cork %s", rel.Tag)
	err = corkget.Install(c, rel, path)
	endSteps(err)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Installed Cork %s: %s\n", rel.Tag, path)
	return nil
}

func runPrepare(args []string) error {
	fs := newFlags("prepare")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	force := fs.BoolP("force", "f", false, "")
	add := fs.StringArray("add", nil, "")
	regs := fs.StringArray("reg", nil, "")
	noReg := fs.Bool("no-reg", false, "")
	provides := fs.StringSlice("provides", nil, "")
	rtVersion := fs.String("runtime-version", "", "")
	const help = `doszer prepare - make a game-ready copy of a Windows shell or OS image

Usage: doszer prepare shell [options] SHELL OUTPUT
       doszer prepare os [options] IMAGE OUTPUT

Options:
      --add DIR           lay DIR's files over the result (repeatable)
      --reg FILE          os: import FILE, a REGEDIT4 file (repeatable)
      --no-reg            os: no black desktop, and no boot to import settings
      --provides TAGS     os: write a runtime manifest listing TAGS (win95,win98)
      --runtime-version V version to record (default: read from the system files)
  -n, --dry-run           print the changes without writing OUTPUT
  -f, --force             overwrite OUTPUT
` + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 3, 3); !ok {
		return err
	}
	var rep *prepare.Report
	var err error
	if fs.Arg(0) != "os" && (len(*regs) > 0 || *noReg || len(*provides) > 0) {
		return errors.New("--reg, --no-reg and --provides apply to prepare os")
	}
	switch fs.Arg(0) {
	case "shell":
		rep, err = prepare.Shell(prepare.ShellOptions{
			Input: fs.Arg(1), Output: fs.Arg(2), Add: *add, Version: *rtVersion, DryRun: *dryRun, Force: *force,
		})
	case "os":
		var reg []prepare.RegFile
		if !*noReg {
			reg = append(reg, prepare.RegFile{Name: "black desktop", Data: []byte(prepare.BlackDesktop)})
		} else if len(*regs) > 0 {
			return errors.New("--reg and --no-reg: choose one")
		}
		for _, p := range *regs {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			reg = append(reg, prepare.RegFile{Name: filepath.Base(p), Data: data})
		}
		rep, err = prepare.OS(prepare.OSOptions{
			Input: fs.Arg(1), Output: fs.Arg(2), Add: *add, Reg: reg, Provides: *provides, Version: *rtVersion, DryRun: *dryRun, Force: *force,
		})
	default:
		fmt.Fprint(stderr, help)
		return fmt.Errorf("unknown prepare target %q", fs.Arg(0))
	}
	endSteps(err)
	if err != nil {
		return err
	}
	if abs, err := filepath.Abs(rep.Output); err == nil {
		runlog.Update(func(r *runlog.Report) { r.Archive = abs })
	}
	for _, c := range rep.Changes {
		fmt.Fprintf(stdout, "  %-8s  %s (%s)\n", c.Action, strings.ReplaceAll(c.Path, "/", `\`), c.Why)
	}
	if *dryRun {
		fmt.Fprintf(stdout, "Dry run: would write %s (%d entries)\n", rep.Output, rep.Entries)
	} else {
		fmt.Fprintf(stdout, "Prepared %s (%d entries)\n", rep.Output, rep.Entries)
	}
	return nil
}

func runEnv(args []string) error {
	fs := newFlags("env")
	systemDir := fs.String("system-dir", "", "")
	saveDir := fs.String("save-dir", "", "")
	romDir := fs.String("rom-dir", "", "")
	copyFiles := fs.Bool("copy", false, "")
	from := fs.String("from", "", "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	force := fs.BoolP("force", "f", false, "")
	const help = `doszer env - show the directories, images and tools doszer finds here

Usage: doszer env [options]
       doszer env portable [DIR] [--copy] [--from FILE] [-n] [-f]

Options:
` + flagSystemDir + flagSaveDir + flagROMDir + `      --copy              portable: copy images, archives and saves from the configured directories
      --from FILE         portable: take settings and directories from FILE (implies --copy)
  -n, --dry-run           portable: show what would be done
  -f, --force             portable: overwrite DIR's config.toml
` + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 0, 2); !ok {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		if fs.Arg(0) != "portable" {
			fmt.Fprint(stderr, help)
			return fmt.Errorf("env: unknown action %q", fs.Arg(0))
		}
		return runPortable(fs.Arg(1), *systemDir, *saveDir, *romDir, *from, *copyFiles, *dryRun, *force)
	}
	r, err := env.Read(cfg, *systemDir, *saveDir, *romDir)
	if err != nil {
		return err
	}
	switch format {
	case output.CSV:
		var rows [][]string
		add := func(k, v string) { rows = append(rows, []string{k, v}) }
		add("system_dir", r.SystemDir.Path)
		add("system_dir_from", r.SystemDir.From)
		add("save_dir", r.SaveDir.Path)
		add("save_dir_from", r.SaveDir.From)
		for _, d := range r.ROMDirs {
			add("rom_dir", d.Path)
			add("rom_dir_from", d.From)
		}
		for _, i := range r.Shells {
			add("shell", i.Name)
		}
		for _, i := range r.Images {
			add("image", i.Name+" ("+i.Kind+")")
		}
		for _, s := range r.Settings {
			add(s.Key, s.Value)
		}
		add("ffmpeg", r.FFmpeg)
		add("cache", r.Cache)
		return output.EncodeCSV(stdout, []string{"key", "value"}, rows)
	case output.JSON, output.YAML, output.TOML:
		return output.Encode(stdout, format, r)
	}
	env.Print(stdout, r)
	return nil
}

func runInfo(args []string) error {
	fs := newFlags("info")
	const help = `doszer info - show what an archive or source directory holds

Usage: doszer info FILE.dosz|SOURCE...

Options:
` + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 1, 1<<20); !ok {
		return err
	}
	var data []info.Data
	// The Pure DOS DAT, for archives without a disc: fetched when a week
	// old, else as cached; info goes on without one.
	var dat *puredos.DB
	datLoaded := false
	for i, p := range fs.Args() {
		var r *info.Report
		var err error
		if fi, serr := os.Stat(p); serr == nil && fi.IsDir() {
			status.Step("Reading %s", filepath.Base(p))
			r, err = info.ReadSource(p)
		} else {
			if !datLoaded {
				status.Step("Loading the Pure DOS DAT")
				dat, _ = puredos.Select()
				datLoaded = true
			}
			status.Step("Reading %s", filepath.Base(p))
			r, err = info.ReadWith(p, dat)
		}
		endSteps(err)
		if err != nil {
			return err
		}
		if format.Structured() {
			data = append(data, r.Data())
			continue
		}
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		info.Print(stdout, r)
	}
	switch format {
	case output.CSV:
		rows := make([][]string, len(data))
		for i, d := range data {
			rows[i] = d.CSVRow()
		}
		return output.EncodeCSV(stdout, info.CSVHeader, rows)
	case output.JSON, output.YAML, output.TOML:
		return output.Encode(stdout, format, struct {
			Archives []info.Data `json:"archives" yaml:"archives" toml:"archives"`
		}{data})
	}
	return nil
}

func runSet(args []string) error {
	fs := newFlags("set")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	parent := fs.String("parent", "", "")
	noParent := fs.Bool("no-parent", false, "")
	osName := fs.String("os", "", "")
	shell := fs.String("shell", "", "")
	const help = `doszer set - change archives' parent, OS image or shell in place

Usage: doszer set [options] FILE.dosz...

Options:
  -n, --dry-run           print the changes without writing
      --parent [OLD:]NEW  set the parent archive, only where it is OLD
      --no-parent         remove the parent
      --os [OLD:]NEW      set the OS image, only where it is OLD
      --shell [OLD:]NEW   set the shell, only where it is OLD
` + flagNoLog + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 1, 1<<20); !ok {
		return err
	}
	opts := repack.SetOptions{DryRun: *dryRun}
	if fs.Changed("parent") && *noParent {
		return errors.New("--parent and --no-parent are exclusive")
	}
	if fs.Changed("parent") {
		opts.Parent = new(repack.Change)
		*opts.Parent = repack.ParseChange(*parent)
		if opts.Parent.To == "" {
			return errors.New("--parent: empty name (--no-parent removes it)")
		}
	}
	if *noParent {
		opts.Parent = &repack.Change{}
	}
	for _, f := range []struct {
		name string
		val  *string
		dst  **repack.Change
	}{{"os", osName, &opts.OS}, {"shell", shell, &opts.Shell}} {
		if !fs.Changed(f.name) {
			continue
		}
		c := repack.ParseChange(*f.val)
		if c.To == "" {
			return fmt.Errorf("--%s: empty name", f.name)
		}
		*f.dst = &c
	}
	show := opts.Parent == nil && opts.OS == nil && opts.Shell == nil
	if show {
		runlog.Discard() // only shows: nothing to record
	}
	var err error
	if opts.Provenance, err = provenance(); err != nil {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	warned := map[string]bool{}

	type result struct {
		File    string        `json:"file" yaml:"file" toml:"file"`
		Changed bool          `json:"changed" yaml:"changed" toml:"changed"`
		Before  manifest.Boot `json:"before" yaml:"before" toml:"before"`
		After   manifest.Boot `json:"after" yaml:"after" toml:"after"`
		Skipped []string      `json:"skipped,omitempty" yaml:"skipped,omitempty" toml:"skipped,omitempty"`
		Error   string        `json:"error,omitempty" yaml:"error,omitempty" toml:"error,omitempty"`
	}
	var results []result
	failed := 0
	for _, p := range fs.Args() {
		name := filepath.Base(p)
		o := opts
		o.Path = p
		if show {
			o.DryRun = true
		}
		res, err := repack.Set(o)
		if err == nil && res.Changed() && !show && fs.NArg() == 1 {
			recordArchive(p)
		}
		if err == nil && res.Changed() && !show && !format.Structured() {
			k := res.After.Shell + "\x00" + res.After.OS
			if !warned[k] {
				warned[k] = true
				defer warnMissingImage(&res.After, cfg.Paths.System)
			}
		}
		if format.Structured() {
			r := result{File: p}
			if err != nil {
				failed++
				r.Error = err.Error()
			} else {
				r.Changed, r.Before, r.After, r.Skipped = res.Changed() && !show, res.Before, res.After, res.Skipped
			}
			results = append(results, r)
			continue
		}
		if err != nil {
			logError(err)
			failed++
			continue
		}
		switch {
		case show:
			fmt.Fprintf(stdout, "%s: %s\n", name, describeBoot(res.Before))
		case res.Changed():
			verb := "Changed"
			if opts.DryRun {
				verb = "Would change"
			}
			fmt.Fprintf(stdout, "%s %s: %s, was %s\n", verb, name, describeBoot(res.After), describeBoot(res.Before))
		default:
			why := "already set"
			if len(res.Skipped) > 0 {
				why = strings.Join(res.Skipped, "; ")
			}
			fmt.Fprintf(stdout, "Left %s: %s\n", name, why)
		}
	}
	switch format {
	case output.CSV:
		rows := make([][]string, len(results))
		for i, r := range results {
			rows[i] = []string{r.File, strconv.FormatBool(r.Changed), r.After.Exec, r.After.Shell, r.After.OS, r.After.Parent, r.Before.Shell, r.Before.OS, r.Before.Parent, strings.Join(r.Skipped, "; "), r.Error}
		}
		if err := output.EncodeCSV(stdout, []string{"file", "changed", "exec", "shell", "os", "parent", "was_shell", "was_os", "was_parent", "skipped", "error"}, rows); err != nil {
			return err
		}
	case output.JSON, output.YAML, output.TOML:
		if err := output.Encode(stdout, format, struct {
			Archives []result `json:"archives" yaml:"archives" toml:"archives"`
		}{results}); err != nil {
			return err
		}
	}
	if failed > 0 {
		if format.Structured() {
			return errQuiet
		}
		return fmt.Errorf("%d of %d archives failed", failed, fs.NArg())
	}
	return nil
}

// describeBoot is a boot section in a few words, for set's output.
func describeBoot(b manifest.Boot) string {
	var parts []string
	switch {
	case b.OS != "":
		parts = append(parts, "OS image "+b.OS)
	case b.Shell != "":
		parts = append(parts, "shell "+b.Shell)
	case b.Exec != "":
		parts = append(parts, "starts "+b.Exec)
	default:
		parts = append(parts, "start menu")
	}
	if b.Parent != "" {
		parts = append(parts, "parent "+b.Parent)
	}
	return strings.Join(parts, ", ")
}

// chooseBoot sets init's boot model from what the source's programs need
// (platform.Needs), or the model boot forces ("dos", "shell", "os"): DOS
// for a DOS game or one with a DOS version, a shell for Windows 3.x, an
// OS image for Windows 9x. The shell or image is defaults.shell or
// defaults.os if configured, else the first well-known name found in the
// system directory here, which init says, since the archive may be played
// elsewhere. A DOS game with exactly one program to start gets exec. It
// prints one line saying what it chose and why.
func chooseBoot(o *manifest.TemplateOptions, source, systemDir, boot string, cfg config.Config) error {
	status.Step("Looking at the programs")
	progs, err := platform.Scan(source)
	endSteps(err)
	if err != nil {
		return err
	}
	need := platform.Needs(progs)
	game := need.Game
	if systemDir == "" {
		systemDir = config.FindSystemDir().Path
	}
	why := fmt.Sprintf("The game needs %s (%s found)", need, plural(len(progs), "program"))
	switch {
	case boot != "":
		why = fmt.Sprintf("--boot %s (the game needs %s)", boot, need)
	case game.Platform == platform.NotProgram:
		why = "No programs found"
	case need.Setup.Platform != platform.NotProgram:
		why += fmt.Sprintf(" (setup: %s)", need.Setup)
	}
	win98 := platform.Target{Platform: platform.Win32, Major: 4, Minor: 10}
	pick := func(key, configured string, shell bool, names []string) (string, string) {
		if configured != "" {
			return configured, key + " = " + configured + " (defaults." + key + ")"
		}
		if p := install.FindSystemFile(systemDir, shell, names); p != "" {
			return p, key + " = " + p + " (found here; defaults." + key + " picks one everywhere)"
		}
		msg := "no " + key + " found here: set boot." + key + " in the manifest, --" + key + " or defaults." + key
		if !shell && game.Platform == platform.Win32 && !game.Less(win98) {
			if p := install.FindSystemFile(systemDir, false, install.Win95Names); p != "" {
				msg += " (" + p + " is Windows 95, too old)"
			}
		}
		return "", msg
	}
	model := boot
	if model == "" {
		switch {
		case need.DOS, game.Platform == platform.DOS, game.Platform == platform.NotProgram:
			model = "dos"
		case game.Platform == platform.Win16:
			model = "shell"
		case game.Platform == platform.Win32:
			model = "os"
		case game.Platform == platform.OS2:
			fmt.Fprintf(stdout, "%s: no boot model for OS/2\n", why)
			return nil
		}
	}
	var msg string
	switch model {
	case "dos":
		msg = "plain DOS model"
		if need.DOS && boot == "" {
			key := "--shell"
			if game.Platform == platform.Win32 {
				key = "--os"
			}
			msg += " (" + key + " for the Windows version)"
		}
		starters := platform.Starters(progs)
		prog, via := "", ""
		if p := start.Pick(starters, o.Name); p != nil {
			prog = p.Path
			if bat := platform.Launcher(source, prog); bat != "" {
				prog, via = bat, path.Base(prog)
			}
		}
		if p, ok := platform.DOSPath(prog); ok && prog != "" {
			o.Exec = p
			msg += ", exec = " + p
			var notes []string
			if via != "" {
				notes = append(notes, "runs "+strings.ToUpper(via))
			}
			if len(starters) > 1 {
				notes = append(notes, fmt.Sprintf("named like the game, of %d programs", len(starters)))
			}
			if len(notes) > 0 {
				msg += " (" + strings.Join(notes, "; ") + ")"
			}
			break
		}
		switch {
		case len(starters) > 1 && len(starters) <= 5:
			var names []string
			for _, p := range starters {
				names = append(names, p.Path)
			}
			msg += "; " + strings.Join(names, ", ") + " could start it (--exec)"
		}
	case "shell":
		o.Shell, msg = pick("shell", cfg.Defaults.Shell, true, install.ShellNames)
	case "os":
		names := install.Win95Names
		if game.Platform == platform.Win32 && !game.Less(win98) {
			names = install.Win98Names // a Windows 95 image won't do
		}
		// A shell that provides Windows 9x (Cork, the free runtime) runs
		// the game when there is one: no Windows install needed. --os
		// names an image instead.
		if game.Platform == platform.Win32 {
			for _, f := range install.SystemFiles(systemDir) {
				if f.Shell && f.Runtime.Win9x() && f.Runs(game) {
					o.Shell, msg = f.Name, "shell = "+f.Name+" (found here; provides Windows 9x, so no OS image)"
					model = "shell"
					break
				}
			}
		}
		if o.Shell == "" {
			o.OS, msg = pick("os", cfg.Defaults.OS, false, names)
		}
	}
	fmt.Fprintf(stdout, "%s: %s\n", why, msg)
	if boot == "" {
		runlog.Decide("boot model", model, why)
	}
	switch {
	case o.Exec != "":
		runlog.Decide("boot.exec", o.Exec, msg)
	case o.Shell != "":
		runlog.Decide("boot.shell", o.Shell, msg)
	case o.OS != "":
		runlog.Decide("boot.os", o.OS, msg)
	}
	if winME := (platform.Target{Platform: platform.Win32, Major: 4, Minor: 90}); model == "os" && game.Platform == platform.Win32 && winME.Less(game) {
		fmt.Fprintf(stderr, "[WARN] %s programs may not run under Windows 9x\n", game)
	}
	return nil
}

// runConfig implements `doszer config`.
func runConfig(args []string) error {
	fs := newFlags("config")
	file := fs.String("file", "", "")
	current := fs.Bool("current", false, "")
	force := fs.BoolP("force", "f", false, "")
	const help = `doszer config - show, change or write doszer's configuration

Usage: doszer config [options]
       doszer config get KEY
       doszer config set KEY VALUE...
       doszer config unset KEY
       doszer config init [FILE]

Options:
      --file FILE         config file set, unset and init write (default: the user config)
      --current           init: write the settings in effect, not only defaults
  -f, --force             init: overwrite FILE
` + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 0, 1<<20); !ok {
		return err
	}
	a := fs.Args()
	target := func() (string, error) {
		if *file != "" {
			return *file, nil
		}
		return config.UserConfigPath()
	}
	need := func(n int) error {
		if len(a) != n {
			fmt.Fprint(stderr, help)
			return errUsage
		}
		return nil
	}

	if len(a) == 0 {
		settings, err := config.Settings("")
		if err != nil {
			return err
		}
		switch format {
		case output.CSV:
			var rows [][]string
			for _, s := range settings {
				rows = append(rows, []string{s.Key, s.Value, s.From})
			}
			return output.EncodeCSV(stdout, []string{"key", "value", "from"}, rows)
		case output.Fancy, output.Plain:
			width := 0
			for _, s := range settings {
				width = max(width, len(s.Key))
			}
			for _, s := range settings {
				v := s.Value
				if v == "" {
					v = "(none)"
				}
				fmt.Fprintf(stdout, "%-*s  %s [%s]\n", width, s.Key, v, s.From)
			}
			return nil
		}
		return output.Encode(stdout, format, struct {
			Settings []config.Setting `json:"settings" yaml:"settings" toml:"settings"`
		}{settings})
	}

	switch a[0] {
	case "get":
		if err := need(2); err != nil {
			return err
		}
		settings, err := config.Settings("")
		if err != nil {
			return err
		}
		for _, s := range settings {
			if s.Key == a[1] {
				fmt.Fprintln(stdout, s.Value)
				return nil
			}
		}
		if err := config.CheckKey(a[1]); err != nil {
			return err
		}
		return nil // a table entry no file sets
	case "set":
		if len(a) < 3 {
			fmt.Fprint(stderr, help)
			return errUsage
		}
		p, err := target()
		if err != nil {
			return err
		}
		if err := config.Set(p, a[1], a[2:]...); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Set %s in %s\n", a[1], p)
		return nil
	case "unset":
		if err := need(2); err != nil {
			return err
		}
		p, err := target()
		if err != nil {
			return err
		}
		if err := config.Unset(p, a[1]); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Unset %s in %s\n", a[1], p)
		return nil
	case "init":
		if len(a) > 2 {
			fmt.Fprint(stderr, help)
			return errUsage
		}
		p := *file
		if len(a) == 2 {
			p = a[1]
		}
		if p == "" {
			var err error
			if p, err = config.UserConfigPath(); err != nil {
				return err
			}
		}
		set, keys := config.Default(), map[string]bool{}
		if *current {
			var err error
			if set, keys, err = config.Current(""); err != nil {
				return err
			}
		}
		text := config.Template(set, keys)
		if p == "-" {
			fmt.Fprint(stdout, text)
			return nil
		}
		if _, err := os.Stat(p); err == nil && !*force {
			return fmt.Errorf("%s exists (--force overwrites it)", p)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Wrote %s\n", p)
		return nil
	}
	fmt.Fprint(stderr, help)
	return fmt.Errorf("config: unknown action %q", a[0])
}

// runPortable implements `doszer env portable`.
func runPortable(dir, systemDir, saveDir, romDir, from string, copyFiles, dryRun, force bool) error {
	if dir == "" {
		if dir = config.ExeDir(); dir == "" {
			return errors.New("env portable: no DIR given, and doszer's own directory is unknown")
		}
	}
	var (
		settings config.Config
		keys     map[string]bool
		err      error
	)
	if from != "" {
		settings, keys, err = config.LoadFile(from)
		copyFiles = true
	} else {
		settings, keys, err = config.Current("")
	}
	if err != nil {
		return err
	}
	src := settings
	for p, v := range map[*string]string{&src.Paths.System: systemDir, &src.Paths.Saves: saveDir} {
		if v != "" {
			*p = v
		}
	}
	if romDir != "" {
		src.Paths.ROMs = config.List{romDir}
	}
	acts, err := env.Portable(env.PortableOptions{Dir: dir, Settings: settings, Keys: keys, Copy: copyFiles, From: src, DryRun: dryRun, Force: force})
	endSteps(err)
	if format.Structured() {
		if format == output.CSV {
			var rows [][]string
			for _, a := range acts {
				rows = append(rows, []string{a.Action, a.Path, strconv.FormatInt(a.Size, 10), a.Why})
			}
			if e := output.EncodeCSV(stdout, []string{"action", "path", "size", "why"}, rows); e != nil {
				return e
			}
		} else if e := output.Encode(stdout, format, struct {
			Actions []env.PortableAction `json:"actions" yaml:"actions" toml:"actions"`
		}{acts}); e != nil {
			return e
		}
		return err
	}
	var copied, skipped int
	var bytes int64
	for _, a := range acts {
		switch a.Action {
		case "copy":
			copied++
			bytes += a.Size
			if !dryRun {
				continue
			}
		case "skip":
			skipped++
			if a.Why == "already there" {
				continue
			}
		}
		line := fmt.Sprintf("  %-7s %s", a.Action, a.Path)
		if a.Why != "" {
			line += " (" + a.Why + ")"
		}
		fmt.Fprintln(stdout, line)
	}
	if err != nil {
		return err
	}
	verb := "Set up"
	if dryRun {
		verb = "Dry run: would set up"
	}
	fmt.Fprintf(stdout, "%s %s: %s copied (%s), %d skipped\n", verb, dir, plural(copied, "file"), env.Size(bytes), skipped)
	return nil
}

// layoutFlags adds --layout and --folders (config.LayoutOf) to fs.
func layoutFlags(fs *pflag.FlagSet) (layout *string, folders *[]string) {
	return fs.String("layout", "", ""), fs.StringSlice("folders", nil, "")
}

// changedSlice is v if the flag name was given, else nil.
func changedSlice(fs *pflag.FlagSet, name string, v []string) []string {
	if !fs.Changed(name) {
		return nil
	}
	return v
}

// layoutOf is l with --layout and --folders applied.
func layoutOf(fs *pflag.FlagSet, l config.Layout, layout string, folders []string) (config.Layout, error) {
	if !fs.Changed("folders") {
		folders = nil
	}
	return config.LayoutOf(l, layout, folders)
}

// runGUI implements `doszer gui`.
func runGUI(args []string) error {
	fs := newFlags("gui")
	systemDir := fs.String("system-dir", "", "")
	saveDir := fs.String("save-dir", "", "")
	romDir := fs.String("rom-dir", "", "")
	layout, folders := layoutFlags(fs)
	const help = `doszer gui - open the window listing the archives in the ROM directory

Usage: doszer gui [options] [FILE|DIR...]

Options:
` + flagROMDir + flagLayout + flagFolders + flagSystemDir + flagSaveDir + flagHelp
	if ok, err := parse(fs, args, help, 0, 1<<20); !ok {
		return err
	}
	if _, err := layoutOf(fs, config.Layout{}, *layout, *folders); err != nil {
		return err // checked here, applied over each configuration the window loads
	}
	_, sdlLibs, err := builtin.Extract()
	if err != nil {
		return err
	}
	return gui.Run(gui.Options{
		Open:      fs.Args(),
		ROMDir:    *romDir,
		Layout:    *layout,
		Folders:   changedSlice(fs, "folders", *folders),
		SystemDir: *systemDir,
		SaveDir:   *saveDir,
		SDL:       sdlLibs,
		Version:   version,
	})
}

// runAssociate implements `doszer associate`.
func runAssociate(args []string) error {
	fs := newFlags("associate")
	remove := fs.Bool("remove", false, "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	const help = `doszer associate - make doszer open .dosz files in Explorer, with its icon

Usage: doszer associate [--remove] [-n]

Options:
      --remove            remove the association
  -n, --dry-run           show the registry changes without making them
` + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 0, 0); !ok {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	changes, err := associate(exe, *remove, *dryRun)
	for _, c := range changes {
		fmt.Fprintln(stdout, "  "+c)
	}
	if err != nil {
		return err
	}
	switch {
	case *dryRun:
		fmt.Fprintln(stdout, "Dry run: nothing changed")
	case *remove:
		fmt.Fprintln(stdout, "Removed the .dosz association")
	default:
		fmt.Fprintf(stdout, "Associated .dosz with %s\n", exe)
	}
	return nil
}

// runDeps implements `doszer deps`.
func runDeps(args []string) error {
	fs := newFlags("deps")
	systemDir := fs.String("system-dir", "", "")
	usedBy := fs.Bool("used-by", false, "")
	const help = `doszer deps - show what archives need: parents, shell or OS image

Usage: doszer deps [options] FILE...

Options:
      --used-by           also list the archives beside FILE that have it as a parent
` + flagSystemDir + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 1, 1<<20); !ok {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	sys := config.SystemDirOf(cfg, *systemDir).Path
	type result struct {
		File   string       `json:"file" yaml:"file" toml:"file"`
		Chain  *chain.Chain `json:"chain" yaml:"chain" toml:"chain"`
		Broken string       `json:"broken,omitempty" yaml:"broken,omitempty" toml:"broken,omitempty"`
		UsedBy []string     `json:"used_by,omitempty" yaml:"used_by,omitempty" toml:"used_by,omitempty"`
	}
	var results []result
	broken := false
	for _, f := range fs.Args() {
		if _, err := os.Stat(f); err != nil {
			return err
		}
		c := chain.Resolve(f)
		c.Locate(sys)
		r := result{File: f, Chain: c, Broken: c.Broken()}
		if *usedBy {
			r.UsedBy = chain.UsedBy(filepath.Dir(f), f)
		}
		broken = broken || r.Broken != ""
		results = append(results, r)
	}
	switch format {
	case output.CSV:
		var rows [][]string
		for _, r := range results {
			var names []string
			for _, l := range r.Chain.Links[1:] {
				names = append(names, l.Name)
			}
			rows = append(rows, []string{r.File, strings.Join(names, " > "), r.Chain.Kind, r.Chain.Boot, r.Chain.System, r.Broken})
		}
		if err := output.EncodeCSV(stdout, []string{"file", "parents", "kind", "boot", "system_file", "broken"}, rows); err != nil {
			return err
		}
	case output.Fancy, output.Plain:
		for i, r := range results {
			if i > 0 {
				fmt.Fprintln(stdout)
			}
			printChain(r.Chain, sys)
			if r.Broken != "" {
				fmt.Fprintf(stdout, "Broken:  %s\n", r.Broken)
			}
			if *usedBy {
				if len(r.UsedBy) == 0 {
					fmt.Fprintln(stdout, "Used by: no archive beside it")
				}
				for j, u := range r.UsedBy {
					k := "Used by:"
					if j > 0 {
						k = ""
					}
					fmt.Fprintf(stdout, "%-8s %s\n", k, filepath.Base(u))
				}
			}
		}
	default:
		if err := output.Encode(stdout, format, struct {
			Archives []result `json:"archives" yaml:"archives" toml:"archives"`
		}{results}); err != nil {
			return err
		}
	}
	if broken {
		return errQuiet
	}
	return nil
}

// printChain draws a chain as a tree, down to its shell or OS image.
func printChain(c *chain.Chain, systemDir string) {
	for i, l := range c.Links {
		indent := strings.Repeat("   ", max(0, i-1))
		prefix := ""
		if i > 0 {
			prefix = indent + "└─ "
		}
		var notes []string
		switch {
		case l.Err != "":
			notes = append(notes, l.Err)
		case !l.Found:
			notes = append(notes, "not found")
		case i > 0:
			notes = append(notes, "parent")
		}
		if l.Has {
			ab := "AUTOBOOT.DBP " + l.Autoboot
			if i == c.BootFrom {
				ab += ", in effect"
			} else {
				ab += ", overridden"
			}
			notes = append(notes, ab)
		}
		line := prefix + l.Name
		if len(notes) > 0 {
			line += " (" + strings.Join(notes, "; ") + ")"
		}
		fmt.Fprintln(stdout, line)
	}
	if c.Kind != chain.KindShell && c.Kind != chain.KindOS {
		if c.Boot != "" {
			fmt.Fprintf(stdout, "Boots:   %s, on DOSBox Pure's DOS\n", c.Boot)
		} else {
			fmt.Fprintln(stdout, "Boots:   DOSBox Pure's start menu (no AUTOBOOT.DBP)")
		}
		return
	}
	what := "shell"
	if c.Kind == chain.KindOS {
		what = "OS image"
	}
	indent := strings.Repeat("   ", max(0, len(c.Links)-1))
	state := c.System
	switch {
	case systemDir == "":
		state = "no system directory to look in"
	case c.System == "":
		state = "not in " + systemDir
	}
	fmt.Fprintf(stdout, "%s└─ %s (%s: %s)\n", indent, c.Boot, what, state)
}

// runStart implements `doszer start`.
func runStart(args []string) error {
	fs := newFlags("start")
	force := fs.BoolP("force", "f", false, "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	display := fs.String("display", "", "")
	wait := fs.Bool("wait", false, "")
	systemDir := fs.String("system-dir", "", "")
	const help = `doszer start - list or set the program a source's game starts with

Usage: doszer start [options] SOURCE [PROGRAM]

Options:
      --display MODE      Windows 9x: switch to WxHxBPP first (640x480x8: 256 colours)
  -n, --dry-run           show the change without writing
  -f, --force             replace an existing WINDOWS.BAT
      --wait              Windows 9x: wait for the program's process to end
` + flagSystemDir + flagNoLog + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 1, 2); !ok {
		return err
	}
	source := fs.Arg(0)
	if fs.NArg() == 1 {
		cs, m, err := start.Candidates(source)
		if err != nil {
			return err
		}
		switch format {
		case output.Fancy, output.Plain:
			if len(cs) == 0 {
				fmt.Fprintf(stdout, "No programs installed in %s (%s model)\n", source, m.Model())
				return nil
			}
			width := 0
			for _, c := range cs {
				width = max(width, len(c.Path))
			}
			for _, c := range cs {
				var notes []string
				notes = append(notes, c.Target)
				if c.Runs != "" {
					notes = append(notes, "runs "+c.Runs)
				}
				if c.Likely {
					notes = append(notes, "likeliest")
				}
				if c.Current {
					notes = append(notes, "current")
				}
				fmt.Fprintf(stdout, "  %-*s  %s\n", width, c.Path, strings.Join(notes, ", "))
			}
			return nil
		case output.CSV:
			var rows [][]string
			for _, c := range cs {
				rows = append(rows, []string{c.Path, c.Target, c.Runs, strconv.FormatBool(c.Likely), strconv.FormatBool(c.Current)})
			}
			return output.EncodeCSV(stdout, []string{"path", "target", "runs", "likely", "current"}, rows)
		}
		return output.Encode(stdout, format, struct {
			Model      string            `json:"model" yaml:"model" toml:"model"`
			Candidates []start.Candidate `json:"candidates" yaml:"candidates" toml:"candidates"`
		}{m.Model().String(), cs})
	}
	nine := false // a shell that provides Windows 9x takes the image's script
	if m, err := manifest.Load(source); err == nil && m.Boot.Shell != "" {
		dir := *systemDir
		if dir == "" {
			dir = config.FindSystemDir().Path
		}
		if dir != "" {
			rt, _ := dosruntime.ReadShell(filepath.Join(dir, filepath.FromSlash(m.Boot.Shell)+".dosz"))
			nine = rt.Win9x()
		}
	}
	res, err := start.Set(source, fs.Arg(1), start.Options{Force: *force, DryRun: *dryRun, Display: *display, Wait: *wait, Win9x: nine})
	if err != nil {
		return err
	}
	if format.Structured() {
		return output.Encode(stdout, format, res)
	}
	verb := "Set"
	if *dryRun {
		verb = "Dry run: would set"
	}
	if res.Exec != "" {
		fmt.Fprintf(stdout, "%s boot.exec = %s\n", verb, res.Exec)
		return nil
	}
	fmt.Fprintf(stdout, "%s WINDOWS.BAT (%s model):\n%s", verb, res.Model, strings.ReplaceAll(res.Batch, "\r\n", "\n"))
	return nil
}

// runManifest implements `doszer manifest`.
func runManifest(args []string) error {
	fs := newFlags("manifest")
	const help = `doszer manifest - print an archive's embedded manifest

Usage: doszer manifest FILE.dosz

Options:
` + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}
	data, _, err := repack.EmbeddedManifest(fs.Arg(0))
	if err != nil {
		return fmt.Errorf("%s: %w", fs.Arg(0), err)
	}
	_, err = stdout.Write(data)
	return err
}

// runConvert implements `doszer convert`.
func runConvert(args []string) error {
	fs := newFlags("convert")
	to := fs.String("to", "dosp", "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	const help = `doszer convert - make an archive a parent (.dosp) or a game (.dosz)

Usage: doszer convert [options] FILE

Options:
      --to TYPE           dosp (a parent, files games share) or dosz (a game) (default: dosp)
  -n, --dry-run           show the changes without making them
` + flagNoLog + flagFormatText + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}
	prov, err := provenance()
	if err != nil {
		return err
	}
	res, err := repack.Convert(fs.Arg(0), "."+strings.TrimPrefix(strings.ToLower(*to), "."), *dryRun, prov)
	if res != nil && err == nil {
		recordArchive(res.To)
	}
	if res != nil {
		verb := "Renamed"
		if *dryRun {
			verb = "Dry run: would rename"
		}
		fmt.Fprintf(stdout, "%s %s to %s\n", verb, filepath.Base(res.From), filepath.Base(res.To))
		for _, c := range res.Children {
			fmt.Fprintf(stdout, "  parent of %s\n", filepath.Base(c))
		}
		for _, f := range res.Removed {
			fmt.Fprintf(stdout, "  removed %s\n", f)
		}
	}
	return err
}

// runExport implements `doszer export FILE...`.
func runExport(args []string) error {
	fs := newFlags("export")
	all := fs.Bool("all", false, "")
	to := fs.String("to", "", "")
	toZip := fs.Bool("zip", false, "")
	dir := fs.String("dir", "", "")
	systemDir := fs.String("system-dir", "", "")
	overwrite := fs.Bool("overwrite", false, "")
	withSaves := fs.Bool("saves", false, "")
	prune := fs.Bool("delete", false, "")
	saveDir := fs.String("save-dir", "", "")
	systems := fs.StringSlice("systems", install.Systems, "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	var layouts []string
	for _, l := range export.Layouts {
		layouts = append(layouts, l.Name)
	}
	help := `doszer export - copy archives, with what they need, into a frontend's folders or a ZIP

Usage: doszer export [options] --to LAYOUT FILE...
       doszer export [options] --to LAYOUT --all [DIR...]

Options:
      --all               export every .dosz under DIR (default: the games folders)
      --to LAYOUT         folder layout: ` + strings.Join(layouts, ", ") + `
      --zip               write the layout into a new ZIP in --dir
      --dir DIR           the layout's root folder, or the ZIP's (default: the frontend's settings, or .)
      --systems LIST      ` + strings.Join(install.Systems, ", ") + ` (default: all)
      --overwrite         replace archives that differ (never a shell or OS image; not for --zip)
      --saves             also copy the games' saves (a newer one there is kept)
      --delete            with --all: delete archives there that aren't exported (not for --zip)
  -n, --dry-run           show the copies without making them
` + flagSystemDir + flagSaveDir + flagNoLog + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 0, 1<<20); !ok {
		return err
	}
	if *to == "" || !*all && fs.NArg() == 0 {
		fmt.Fprint(stderr, help)
		return errUsage
	}
	layout, err := export.LayoutNamed(*to)
	if err != nil {
		return err
	}
	if *prune && !*all {
		return errors.New("--delete needs --all: it deletes what the export leaves out, so a partial export would delete the rest")
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	sys := config.SystemDirOf(cfg, *systemDir).Path
	saveDirOf := func(a string) string {
		if !*withSaves {
			return ""
		}
		d, _ := install.GameSaveDir(a, stringOr(*saveDir, cfg.Paths.Saves))
		return d
	}
	paths := fs.Args()
	if *all {
		dirs := paths
		if len(dirs) == 0 {
			dirs = config.DirPaths(config.LibraryDirs(cfg.Layout, config.ROMDirsOf(cfg, "")))
		}
		found, err := findArchives(dirs)
		if err != nil {
			return err
		}
		paths = nil
		for _, p := range found { // parents come with the games using them
			if strings.EqualFold(filepath.Ext(p), ".dosz") {
				paths = append(paths, p)
			}
		}
		if len(paths) == 0 {
			return fmt.Errorf("no .dosz files under %s", strings.Join(dirs, ", "))
		}
	}
	for _, s := range *systems {
		if !slices.Contains(install.Systems, s) {
			return fmt.Errorf("--systems: %s: want %s", s, strings.Join(install.Systems, ", "))
		}
	}
	if paths = export.Filter(paths, *systems, sys); len(paths) == 0 {
		return fmt.Errorf("no games for %s", strings.Join(*systems, ", "))
	}
	if *toZip {
		if *overwrite || *prune {
			return errors.New("--overwrite, --delete: a ZIP export writes a new file")
		}
		return exportZip(paths, sys, *dir, layout, *dryRun, saveDirOf)
	}
	t, err := layout.Find()
	if *dir != "" {
		t, err = layout.At(*dir)
	}
	if err != nil {
		return err
	}
	steps, err := export.Plan(paths, sys, t, *overwrite)
	if err != nil {
		return err
	}
	if *withSaves {
		if t.Saves == "" {
			return errors.New("--saves: no saves folder found")
		}
		steps = append(steps, export.PlanSaves(paths, sys, t, saveDirOf)...)
	}
	if *prune {
		steps = append(steps, export.Prune(steps, t, *systems)...)
	}
	if !*dryRun {
		err = export.Apply(steps, func(s export.Step) { status.Step("Copying %s", filepath.Base(s.To)) })
		endSteps(err)
		if err != nil {
			return err
		}
	}
	switch format {
	case output.CSV:
		rows := make([][]string, len(steps))
		for i, s := range steps {
			rows[i] = []string{s.What, s.Action, s.From, s.To}
		}
		return output.EncodeCSV(stdout, []string{"what", "action", "from", "to"}, rows)
	case output.JSON, output.YAML, output.TOML:
		return output.Encode(stdout, format, struct {
			ROMs  string        `json:"roms" yaml:"roms" toml:"roms"`
			BIOS  string        `json:"bios" yaml:"bios" toml:"bios"`
			Steps []export.Step `json:"steps" yaml:"steps" toml:"steps"`
		}{t.ROMs, t.BIOS, steps})
	}
	fmt.Fprintf(stdout, "ROMs:  %s\nBIOS:  %s (from %s)\n", t.ROMs, t.BIOS, t.From)
	if *withSaves {
		fmt.Fprintf(stdout, "Saves: %s\n", t.Saves)
	}
	fmt.Fprintln(stdout)
	words := map[string]string{export.Copy: "Copied", export.Replace: "Replaced", export.Same: "Same", export.Conflict: "Differs, kept", export.Missing: "Not here", export.Newer: "Newer there", export.Delete: "Deleted"}
	if *dryRun {
		words[export.Copy], words[export.Replace], words[export.Delete] = "Would copy", "Would replace", "Would delete"
	}
	counts := map[string]int{}
	for _, s := range steps {
		counts[s.Action]++
		to := s.To
		if r, err := filepath.Rel(filepath.Dir(t.ROMs), s.To); err == nil && !strings.HasPrefix(r, "..") {
			to = r
		}
		fmt.Fprintf(stdout, "%-14s %s\n", words[s.Action], to)
	}
	if counts[export.Conflict] > 0 && !*overwrite {
		fmt.Fprintln(stdout, "\n--overwrite replaces the archives that differ.")
	}
	if counts[export.Missing] > 0 {
		return fmt.Errorf("%s not found here", plural(counts[export.Missing], "file"))
	}
	return nil
}

// exportZip writes the archives, their parents and images into a new
// ZIP in dir, in layout's folders.
func exportZip(paths []string, sys, dir string, layout export.Layout, dryRun bool, saveDirOf func(string) string) error {
	if dir == "" {
		dir = "."
	}
	if fi, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: no such folder", dir)
	} else if err != nil {
		return err
	} else if !fi.IsDir() {
		return fmt.Errorf("%s: not a folder", dir)
	}
	steps, err := export.Plan(paths, sys, layout.Zip(), false)
	if err != nil {
		return err
	}
	steps = append(steps, export.PlanSaves(paths, sys, layout.Zip(), saveDirOf)...)
	path := export.ZipName(dir, time.Now())
	if !dryRun {
		err = export.WriteZip(path, steps, func(s export.Step) { status.Step("Adding %s", filepath.Base(s.To)) })
		endSteps(err)
		if err != nil {
			return err
		}
	}
	switch format {
	case output.CSV:
		rows := make([][]string, len(steps))
		for i, s := range steps {
			rows[i] = []string{s.What, s.Action, s.From, s.To}
		}
		return output.EncodeCSV(stdout, []string{"what", "action", "from", "to"}, rows)
	case output.JSON, output.YAML, output.TOML:
		return output.Encode(stdout, format, struct {
			Archive string        `json:"archive" yaml:"archive" toml:"archive"`
			Steps   []export.Step `json:"steps" yaml:"steps" toml:"steps"`
		}{path, steps})
	}
	fmt.Fprintf(stdout, "ZIP:  %s\n\n", path)
	word := "Added"
	if dryRun {
		word = "Would add"
	}
	missing := 0
	for _, s := range steps {
		w := word
		if s.Action == export.Missing {
			w, missing = "Not here", missing+1
		}
		fmt.Fprintf(stdout, "%-14s %s\n", w, s.To)
	}
	if missing > 0 {
		return fmt.Errorf("%s not found here", plural(missing, "file"))
	}
	return nil
}

// runChild implements `doszer child PARENT [PROGRAM]`.
func runChild(args []string) error {
	fs := newFlags("child")
	name := fs.String("name", "", "")
	force := fs.BoolP("force", "f", false, "")
	dryRun := fs.BoolP("dry-run", "n", false, "")
	const help = `doszer child - list a parent's programs, or make a game over it starting one

Usage: doszer child [options] PARENT [PROGRAM [OUTPUT.dosz]]

Options:
      --name NAME         the game's name (default: the program's file name)
  -n, --dry-run           show the manifest without building
  -f, --force             replace an existing OUTPUT
` + flagNoLog + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 1, 3); !ok {
		return err
	}
	parent := fs.Arg(0)
	if fs.NArg() == 1 {
		cs, err := start.ParentCandidates(parent)
		if err != nil {
			return err
		}
		switch format {
		case output.Fancy, output.Plain:
			if len(cs) == 0 {
				fmt.Fprintf(stdout, "No programs in %s\n", parent)
				return nil
			}
			width := 0
			for _, c := range cs {
				width = max(width, len(c.Path))
			}
			for _, c := range cs {
				fmt.Fprintf(stdout, "  %-*s  %s\n", width, c.Path, c.Target)
			}
			return nil
		case output.CSV:
			var rows [][]string
			for _, c := range cs {
				rows = append(rows, []string{c.Path, c.Target})
			}
			return output.EncodeCSV(stdout, []string{"path", "target"}, rows)
		}
		return output.Encode(stdout, format, struct {
			Candidates []start.Candidate `json:"candidates" yaml:"candidates" toml:"candidates"`
		}{cs})
	}
	prov, err := provenance()
	if err != nil {
		return err
	}
	res, err := start.Child(parent, fs.Arg(1), start.ChildOptions{Name: *name, Output: fs.Arg(2), Force: *force, DryRun: *dryRun, Provenance: prov})
	if err != nil {
		return err
	}
	if !*dryRun {
		recordArchive(res.Output)
	}
	if format.Structured() {
		return output.Encode(stdout, format, struct {
			Output   string             `json:"output" yaml:"output" toml:"output"`
			Manifest *manifest.Manifest `json:"manifest" yaml:"manifest" toml:"manifest"`
		}{res.Output, res.Manifest})
	}
	if *dryRun {
		data, err := toml.Marshal(res.Manifest)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Dry run: would build %s from:\n\n%s", res.Output, data)
		return nil
	}
	fmt.Fprintf(stdout, "Built %s\n", res.Output)
	return nil
}

// identifyFloppy looks a floppy image up by its SHA-1 in a datfile (any
// Logiqx one; TOSEC's IBM PC Compatibles [IMG] or [IMA] catalogs floppy
// disks), says what it found in one line, and records it in the run's
// dump. Without a datfile, nothing.
func identifyFloppy(rec *runlog.Dump, sum, datPath string) {
	if datPath == "" {
		return
	}
	db, err := redump.Load(datPath)
	if err != nil {
		fmt.Fprintf(stderr, "[WARN] %v\n", err)
		return
	}
	name := db.Name
	if name == "" {
		name = filepath.Base(datPath)
	}
	provider := ""
	if strings.Contains(datPath+" "+name, "TOSEC") {
		provider = "TOSEC"
	}
	rec.Datfile = &runlog.Datfile{Provider: provider, Name: name, Version: db.Version, Source: "external", Path: datPath}
	hits := db.Lookup(sum)
	if len(hits) == 0 {
		fmt.Fprintf(stdout, "Not in %s\n", name)
	} else {
		rec.Redump, rec.Verified = hits[0].Disc, true
		fmt.Fprintf(stdout, "Matches %s (%s)\n", hits[0].Disc, name)
	}
	runlog.Update(func(r *runlog.Report) { r.Dump = rec })
}

// fileSHA1 hashes a file.
func fileSHA1(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// redumpTags are a Redump name's parenthesized tags: region, version,
// date ("Ultimate Doom, The (USA, Europe) (Rerelease) (1997-06-13)").
var redumpTags = regexp.MustCompile(`\s*\([^)]*\)`)

// chooseIDs fills o.IDs from the built-in Wikidata snapshot: the first of
// the game's name and its first disc's Redump name (tags removed) that
// exactly one game has. A title several games share is left alone.
func chooseIDs(o *manifest.TemplateOptions, year int) {
	if !wikidata.Loaded() {
		return
	}
	titles := []string{o.Name}
	if len(o.Media) > 0 && o.Media[0].RedumpName != "" {
		titles = append(titles, strings.TrimSpace(redumpTags.ReplaceAllString(o.Media[0].RedumpName, "")))
	}
	for _, t := range titles {
		gs := wikidata.Find(t, year)
		switch {
		case len(gs) == 1:
			g := gs[0]
			ids := g.IDs
			o.IDs = &ids
			o.IDsFrom = fmt.Sprintf("Wikidata's %s (%d), matched by title", g.Label, g.Year)
			runlog.Decide("ids", g.IDs.Wikidata, "the only Wikidata game titled "+g.Label)
			fmt.Fprintf(stdout, "Wikidata: %s (%d, %s)\n", g.Label, g.Year, g.IDs.Wikidata)
			return
		case len(gs) > 1:
			fmt.Fprintf(stdout, "Wikidata: %d games titled %q; [ids] left for you to fill in\n", len(gs), t)
			return
		}
	}
}

// doscSettings takes the settings a Pure DOS DAT set's DOSC file gives
// every launch (its root DOS.YML) into o: hardware keys as [machine], and
// run_input as boot.input when the game has a startup program to type
// at. Anything [machine] or input can't take (run_path - doszer has
// exec -, a launch variant's settings, patches, config files) is left.
func doscSettings(o *manifest.TemplateOptions, set string) {
	data, err := puredos.FetchDOSC(set)
	if err != nil || data == nil {
		return
	}
	settings, err := puredos.DOSCSettings(data)
	if err != nil {
		return
	}
	m := manifest.Machine{}
	speeds := 0
	var taken []string
	for _, kv := range settings {
		switch {
		case kv[0] == "run_input":
			if (o.Exec != "" || o.Shell != "" || o.OS != "") && manifest.CheckInput(kv[1]) == nil {
				o.Input = kv[1]
				taken = append(taken, kv[0])
			}
		default:
			v, err := manifest.MachineValue(kv[0], kv[1])
			if err != nil {
				continue
			}
			if strings.HasPrefix(kv[0], "cpu_") && kv[0] != "cpu_type" {
				if speeds++; speeds > 1 {
					continue // one speed key (§5.12)
				}
			}
			m[kv[0]] = v
			taken = append(taken, kv[0])
		}
	}
	if len(m) > 0 {
		o.Machine = m
	}
	if len(taken) > 0 {
		o.SettingsFrom = "the Pure DOS DAT's DOSC for " + set
		fmt.Fprintf(stdout, "Pure DOS DAT settings: %s\n", strings.Join(taken, ", "))
		runlog.Decide("machine", strings.Join(taken, ", "), o.SettingsFrom)
	}
}
