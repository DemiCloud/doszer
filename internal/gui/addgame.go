package gui

import (
	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/DemiCloud/doszer/internal/repack"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/corkinstall"
	"github.com/DemiCloud/doszer/internal/dump"
	"github.com/DemiCloud/doszer/internal/flow"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/start"
)

// addGame is Build > Import a disc and Build a folder: a disc in a CD drive, disc image
// files, made into an archive in a ROM folder by the commands a person
// would type - doszer dump (or dump --from), init and build - run one
// after the other in a dialog.
type addGame struct {
	page        int // 0: source, 1: options, 2: start program, 3: folder
	drives      []drive
	drivePicked bool // a drive was clicked: the labels arriving don't change it
	useFiles    bool
	drive       int
	discs       int
	files       []*ui.Field
	name        ui.Field
	boot        int // index into bootChoices
	audio       int // 0 Ogg Vorbis, 1 WAV
	dest        int // index into dests
	dests       []string
	keep        bool
	named       bool // the name was typed, not suggested
	install     bool // run its setup in DOSBox Pure, then choose the program it starts
	embed       bool // include the shell's files: build --embed
	flatten     bool // collapse single-folder chains (C:\VENDOR\GAME to C:\GAME): build --flatten

	// From a Cork manifest: the files are its discs; page 4 asks what it offers.
	useCork  bool
	cork     ui.Field
	corkComp []corkComp
	corkPh   []corkPh

	// Build a folder: game files already on disk, built where they are.
	useFolder   bool
	folder      ui.Field
	hasManifest bool // it has a DOSZ.TOML: init isn't run
	kind        int  // Build a folder: 0 a game (.dosz), 1 a parent (.dosp), files games share

	// Once installed: choosing the program the game starts with.
	plan       *addPlan
	candidates []start.Candidate
	choice     int
	scroll     int            // the report's lines scrolled up from its end
	windows9x  bool           // the game boots an OS image: start --display applies
	retry      *install.Retry // page 3: install's changes span these folders
	colors256  bool           // start --display 640x480x8

	m *pageModal // the open dialog
}

// addPlan is where a game being added goes.
type addPlan struct {
	name, src  string
	root, file string // the ROM folder and the archive's name it goes in
	out        string // the archive, once its folder is known (app.output)
	temp, keep bool
	install    []step   // the install step, to run again
	report     []string // install's output
	folder     bool     // Build a folder, not Import a disc
	result     string   // the install step's install.ResultEnv file
	flatten    bool     // build --flatten
	embed      bool     // build --embed
	session    string   // its runs' runlog session, across dialogs
}

type corkComp struct {
	name string
	on   bool
}

type corkPh struct {
	corkinstall.Placeholder
	val ui.Field
}

var bootChoices = []struct{ label, flag string }{
	{"Auto", ""},
	{"No runtime", "dos"},
	{"Shell", "shell"},
	{"Image", "os"},
}

// openAddGame starts the flow.
func (a *app) openAddGame() {
	if a.add != nil {
		return
	}
	if len(a.romDirs) == 0 {
		a.alert("No ROM folder", "Choose where games go first: Tools, Settings, Games (ROMs).")
		return
	}
	g := &addGame{drives: dumpDrives(), discs: 1, keep: true, install: true, flatten: true}
	if !haveFFmpeg() {
		g.audio = 1 // WAV: Ogg Vorbis is encoded by ffmpeg
	}
	g.useFiles = len(g.drives) == 0
	g.pickDrive()
	// The CDs' labels, read in the background: a drive spinning up
	// doesn't hold up the window.
	go func(ds []drive) { a.driveCh <- driveMedia(ds) }(g.drives)
	g.files = []*ui.Field{{Placeholder: "A disc image, a floppy image or a game's archive"}}
	g.name.Placeholder = "The game's name"
	g.cork.Placeholder = "The Cork manifest (.toml)"
	g.name.OnChange = func() { g.named = true }
	// Where it can go: each ROM folder (its system's subfolder in it, by
	// the layout, once init has chosen the boot model).
	for _, d := range a.romDirs {
		g.dests = append(g.dests, d.Path)
	}
	a.showAdd(g)
}

// showAdd opens g's dialog, on its page.
func (a *app) showAdd(g *addGame) {
	m := &pageModal{
		size:  ui.Size{W: 712, H: 440},
		draw:  func(c *ui.Canvas, r ui.Rect) { a.drawAddGame(c, g, r) },
		event: func(e ui.Event) bool { return a.addGameEvent(g, e) },
		onClose: func() {
			if a.add == g {
				a.add = nil
			}
			a.focusOn(nil)
		},
	}
	g.m = m
	a.add = g
	a.addSync(g)
	a.openModal(m)
}

// closeAdd closes g's dialog.
func (a *app) closeAdd(g *addGame) {
	g.m.close()
	if a.add == g {
		a.add = nil
	}
}

// addSync makes the dialog's title and buttons those of g's page.
func (a *app) addSync(g *addGame) {
	m := g.m
	if m == nil {
		return
	}
	m.title = g.title()
	m.buttons = a.addButtons(g)
	if m.ud != nil {
		m.ud.Title, m.ud.Right = m.title, m.buttons
	}
}

// title is the dialog's title: the flow and the page's question.
func (g *addGame) title() string {
	what := "Import a disc"
	if g.useFolder {
		what = "Build a folder"
	}
	switch g.page {
	case 1:
		return what + ": how should it be built?"
	case 2:
		return what + ": which program starts it?"
	case 3:
		return what + ": which folder is the game?"
	case 4:
		return what + ": what to install?"
	}
	return what + ": where is it?"
}

// addButtons are the dialog's buttons for g's page.
func (a *app) addButtons(g *addGame) []ui.DialogButton {
	cancel := ui.DialogButton{Label: "Cancel", Cancel: true, Do: func() {
		if g.retry != nil {
			a.say("Save kept: "+g.retry.From, false)
		} else if g.plan != nil {
			a.say("The installed game is kept in "+g.plan.src, false)
		}
	}}
	back := ui.DialogButton{Label: "Back", Keep: true, Do: func() { g.page = 0; a.focusOn(nil); a.addSync(g) }}
	main := func(label string, fn func()) ui.DialogButton {
		return ui.DialogButton{Label: label, Default: true, Keep: true, Do: fn}
	}
	switch g.page {
	case 0:
		return []ui.DialogButton{cancel, main("Next", a.addGameNext)}
	case 1:
		return []ui.DialogButton{cancel, back, main("Build", a.addGameRun)}
	case 4:
		return []ui.DialogButton{cancel, back, main("Build", a.addGameCorkRun)}
	case 2:
		if len(g.candidates) > 0 {
			return []ui.DialogButton{cancel,
				{Label: "Build without", Keep: true, Do: func() { a.addGameFinish(false) }},
				main("Build", func() { a.addGameFinish(true) })}
		}
		return []ui.DialogButton{cancel,
			{Label: "Build anyway", Keep: true, Do: func() { a.addGameFinish(false) }},
			main("Install again", func() {
				p := g.plan
				a.closeAdd(g)
				a.runPlan(p, p.install, a.installed(p))
			})}
	}
	return []ui.DialogButton{cancel, main("Extract", a.addGameExtract)}
}

// addGameEvent is the page's own events: a disc dropped on page 0 is added,
// the wheel scrolls install's report.
func (a *app) addGameEvent(g *addGame, e ui.Event) bool {
	switch e.Kind {
	case ui.EventDropFile:
		if g.page == 0 && !g.useFolder {
			for _, p := range e.Files {
				g.useFiles = true
				g.addFile(p)
			}
			a.dirty = true
			return true
		}
	case ui.EventWheel:
		if g.page == 2 {
			g.scroll = max(0, g.scroll+int(e.Wheel)*3)
			a.dirty = true
			return true
		}
	}
	return false
}

// openBuildFolder starts the flow on a folder of the game's files.
func (a *app) openBuildFolder() {
	a.openAddGame()
	if g := a.add; g != nil {
		g.useFolder, g.useFiles = true, false
		a.addSync(g)
		g.folder.Placeholder = "The folder with the game's files (and its discs)"
		g.install = false
		a.focusOn(&g.folder)
	}
}

// pickDrive selects the first drive holding a disc, unless one was
// chosen.
func (g *addGame) pickDrive() {
	if g.drivePicked {
		return
	}
	for i, d := range g.drives {
		if d.disc {
			g.drive = i
			return
		}
	}
}

// drivesRead takes the drives with their media (driveMedia) for an open
// Import, if it still lists the same drives.
func (a *app) drivesRead(ds []drive) {
	g := a.add
	if g == nil || len(g.drives) != len(ds) {
		return
	}
	for i := range ds {
		if ds[i].path != g.drives[i].path {
			return
		}
	}
	g.drives = ds
	g.pickDrive()
	a.dirty = true
}

// suggestName is a name from a disc image's file name or a disc's label,
// without Redump's region and version tags: "Betrayal in Antara (USA)
// (Disc 1).cue" is Betrayal in Antara. In a label, a disc number is
// dropped only where it is set apart (ANTARA_1, MYST_CD2); a number run
// on is the title's own: FALCON3 is Falcon 3.
var (
	tags       = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
	discNumber = regexp.MustCompile(`(?:[ _-]+(?:DIS[CK]|CD)?|[ _-]*(?:DIS[CK]|CD))[ _-]*\d+$`)
	runOnDigit = regexp.MustCompile(`([A-Z])(\d+)$`)
)

func suggestName(s string) string {
	s = strings.TrimSuffix(filepath.Base(s), filepath.Ext(s))
	s = strings.TrimSpace(tags.ReplaceAllString(s, ""))
	if s == strings.ToUpper(s) { // a disc label
		s = discNumber.ReplaceAllString(s, "")
		s = runOnDigit.ReplaceAllString(s, "$1 $2")
		s = strings.TrimSpace(strings.ReplaceAll(s, "_", " "))
		if s != "" {
			s = strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
		}
	}
	return s
}

// safeName makes name a file name on every system.
func safeName(name string) string { return manifest.SafeName(name) }

// addGameNext moves from the source page to the options.
func (a *app) addGameNext() {
	g := a.add
	if g.useFolder {
		dir := strings.TrimSpace(g.folder.Text)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			a.say("Choose the game's folder first", true)
			return
		}
		g.hasManifest = false
		name := filepath.Base(dir)
		if m, err := manifest.Load(dir); err == nil {
			g.hasManifest, name = true, m.Name
		}
		if !g.named {
			g.name.Set(name)
		}
		// A folder of only discs needs installing; an installed game not.
		g.install = !flow.HasInstalledPrograms(dir)
		g.named, g.page = false, 1
		a.addSync(g)
		a.focusOn(&g.name)
		return
	}
	if g.useFiles {
		var files []*ui.Field
		for _, f := range g.files {
			if strings.TrimSpace(f.Text) != "" {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			a.say("Choose a disc image first", true)
			return
		}
		for _, f := range files {
			if _, err := os.Stat(strings.TrimSpace(f.Text)); err != nil {
				a.say(err.Error(), true)
				return
			}
		}
		g.files = files
		if g.useCork {
			a.addGameCorkNext()
			return
		}
		if !g.named {
			g.name.Set(suggestName(strings.TrimSpace(files[0].Text)))
		}
		// A game's archive holds it installed: no setup to run.
		for _, f := range files {
			if p := strings.TrimSpace(f.Text); dump.IsArchive(p) {
				if k, err := dump.ArchiveKind(p); err == nil && k == dump.ArchiveFiles {
					g.install = false
				}
			}
		}
	} else {
		if len(g.drives) == 0 {
			a.say("No CD or floppy drive found", true)
			return
		}
		if !g.named && g.drives[g.drive].label != "" && runtime.GOOS == "windows" {
			g.name.Set(suggestName(g.drives[g.drive].label))
		}
	}
	g.named = false
	g.page = 1
	a.addSync(g)
	a.focusOn(&g.name)
}

// addGameRun runs the commands.
func (a *app) addGameRun() {
	g := a.add
	name := safeName(g.name.Text)
	if name == "" {
		a.say("The game needs a name", true)
		return
	}
	srcs := config.SourcesDirOf(a.cfg)
	temp := srcs.Path == "" && !g.useFolder
	src := filepath.Join(srcs.Path, name)
	if g.useFolder {
		src = strings.TrimSpace(g.folder.Text)
	}
	if temp {
		dir, err := os.MkdirTemp("", "doszer-source-")
		if err != nil {
			a.say(err.Error(), true)
			return
		}
		src = filepath.Join(dir, name)
	}
	fo := flow.Options{Name: g.name.Text, Source: src, Folder: g.useFolder, Init: !g.hasManifest,
		Boot: bootChoices[g.boot].flag, SystemDir: a.o.SystemDir}
	if g.audio == 1 {
		fo.Audio = "wav"
	}
	switch {
	case g.useFolder:
	case g.useFiles:
		for _, f := range g.files {
			fo.Files = append(fo.Files, strings.TrimSpace(f.Text))
		}
	default:
		fo.Drive, fo.Floppy, fo.Discs = g.drives[g.drive].path, g.drives[g.drive].floppy, g.discs
	}
	steps := flowSteps(flow.Prepare(fo))
	plan := &addPlan{name: g.name.Text, src: src, root: g.dests[g.dest], file: name + g.ext(), temp: temp, keep: (g.keep || g.useFolder) && !temp, folder: g.useFolder, flatten: g.flatten, embed: g.embed}
	if !g.install {
		// An installed game in a folder: choose (or change) what it starts
		// with before building.
		if g.useFolder && flow.HasInstalledPrograms(src) {
			a.closeAdd(g)
			if len(steps) == 0 {
				a.chooseStart(plan)
				return
			}
			a.runPlan(plan, steps, func(err error) {
				if err == nil {
					a.chooseStart(plan)
				}
			})
			return
		}
		a.closeAdd(g)
		a.runPlan(plan, append(steps, a.buildStep(plan)), a.added(plan))
		return
	}
	if f, err := os.CreateTemp("", "doszer-install-*.json"); err == nil {
		f.Close()
		plan.result = f.Name()
	}
	steps = append(steps, flowSteps(flow.Install(src, a.o.SystemDir, "", plan.result))...)
	plan.install = steps[len(steps)-2:]
	a.closeAdd(g)
	a.runPlan(plan, steps, a.installed(plan))
}

// installed ends an install run: its output stays up, read before Next
// moves on to choosing the program. Changes spanning folders none of
// which stands out go to choosing the folder.
func (a *app) installed(plan *addPlan) func(error) {
	return func(err error) {
		if err != nil {
			if r := install.ReadRetry(plan.result); r != nil {
				a.closeDialog(a.dialog)
				a.showAdd(&addGame{page: 3, plan: plan, retry: r, dests: []string{plan.root}, useFolder: plan.folder})
				return
			}
			a.say("Kept in "+plan.src, true)
			return
		}
		os.Remove(plan.result)
		if d := a.dialog; d != nil && d.job != nil {
			plan.report = d.job.lines()
			d.buttons = []dialogButton{a.copyAll(d), {label: "Next", style: btnAccent, fn: func() { a.chooseStart(plan) }}}
		} else {
			a.chooseStart(plan)
		}
	}
}

// addGameExtract extracts the chosen folder from the install session's
// kept save (install --from), then goes on as after the session.
func (a *app) addGameExtract() {
	g := a.add
	p, r := g.plan, g.retry
	ex := flow.Extract(p.src, a.o.SystemDir, r, r.Folders[g.choice].Name)
	os.Remove(p.result) // a failure now is the extraction's, not the folder's
	a.closeAdd(g)
	next := a.installed(p)
	a.runPlan(p, flowSteps([]flow.Step{ex}), func(err error) {
		if err == nil {
			os.Remove(r.From)
			if r.Content != "" {
				os.RemoveAll(filepath.Dir(r.Content))
			}
		}
		next(err)
	})
}

// runPlan runs a step of p's flow: its runs logged as one session.
func (a *app) runPlan(p *addPlan, steps []step, after func(err error)) {
	if p.session == "" {
		p.session = newSession()
	}
	a.runSession("Build "+p.name, p.session, steps, after)
}

// buildStep builds plan's archive, in its ROM folder or, under a
// subfolder per system, in its system's: known only once init has
// written the manifest, so worked out when the step starts.
func (a *app) buildStep(p *addPlan) step {
	return step{late: func() ([]string, error) {
		out, err := a.output(p.root, p.file, func() (string, error) { return flow.SourceSystem(p.src, a.o.SystemDir) })
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { // a system's subfolder, the first time
			return nil, err
		}
		p.out = out
		return flow.Build(p.src, out, p.flatten, p.embed, "").Args, nil
	}}
}

// output is where an archive named file goes in the ROM folder root:
// root itself, or the subfolder of its system (from system) by the
// layout.
func (a *app) output(root, file string, system func() (string, error)) (string, error) {
	sys := ""
	if a.cfg.Layout.Systems {
		var err error
		if sys, err = system(); err != nil {
			return "", err
		}
	}
	return flow.Output(root, a.cfg.Layout, sys, file), nil
}

// flowSteps are a flow's steps, as the dialog runs them.
func flowSteps(fs []flow.Step) []step {
	out := make([]step, len(fs))
	for i, f := range fs {
		out[i] = step{args: f.Args, prompt: f.Prompt, env: f.Env}
	}
	return out
}

// added is what happens once a game is built: its dump removed unless
// kept, the list read again with the new archive selected.
func (a *app) added(p *addPlan) func(error) {
	return func(err error) {
		if err != nil {
			return
		}
		if !p.keep {
			if p.temp {
				os.RemoveAll(filepath.Dir(p.src))
			} else {
				os.RemoveAll(p.src)
			}
		}
		if strings.EqualFold(filepath.Ext(p.out), repack.ExtParent) {
			a.show(pageParents)
		} else {
			a.selectAfterScan = p.out
		}
		a.rescan()
		a.say("Built "+filepath.Base(p.out), false)
	}
}

// chooseStart asks which installed program starts the game (the list
// `doszer start SOURCE` prints), then sets it and builds.
func (a *app) chooseStart(p *addPlan) {
	cs, m, err := start.Candidates(p.src)
	if err != nil {
		a.alert("Can't read the installed game", err.Error())
		return
	}
	g := &addGame{page: 2, plan: p, candidates: cs, dests: []string{p.root}, useFolder: p.folder,
		windows9x: m.Model() == manifest.ModelOS}
	for i, c := range cs {
		if c.Current {
			g.choice = i
			break
		}
		if c.Likely {
			g.choice = i
		}
	}
	if a.dialog != nil {
		a.closeDialog(a.dialog)
	}
	a.showAdd(g)
}

// addGameFinish sets the chosen program (doszer start) and builds.
func (a *app) addGameFinish(set bool) {
	g := a.add
	p := g.plan
	var steps []step
	if set && len(g.candidates) > 0 {
		display := ""
		if g.windows9x && g.colors256 {
			display = "640x480x8"
		}
		steps = append(steps, flowSteps([]flow.Step{flow.Start(p.src, g.candidates[g.choice].Path, display, "")})...)
	}
	steps = append(steps, a.buildStep(p))
	a.closeAdd(g)
	a.runPlan(p, steps, a.added(p))
}

func itoa(n int) string { return strconv.Itoa(n) }

// drawAddGame draws the dialog's body: g's page.
func (a *app) drawAddGame(c *ui.Canvas, g *addGame, r ui.Rect) {
	switch g.page {
	case 0:
		a.addGameSource(c, g, r.X, r.Y, r.W)
	case 1:
		a.addGameOptions(c, g, r.X, r.Y, r.W)
	case 2:
		a.addGameStart(c, g, r.X, r.Y, r.W, r.Y+r.H)
	case 3:
		a.addGameFolder(c, g, r.X, r.Y, r.W, r.Y+r.H)
	case 4:
		a.addGameCork(c, g, r.X, r.Y, r.W, r.Y+r.H)
	}
}

// option draws a selectable card and returns the y below it.
func (a *app) option(c *ui.Canvas, x, y, w int32, on bool, title, detail string, fn func()) int32 {
	h := a.px(54)
	bg := colCard
	rect := ui.Rect{X: x, Y: y, W: w, H: h}
	if c.Hovered(rect) {
		bg = colCardHover
	}
	if on {
		a.outline(x, y, w, h, a.px(8), a.px(2), colAccent, colCardSel)
	} else {
		a.round(x, y, w, h, a.px(8), bg)
	}
	dot := "○"
	if on {
		dot = "●"
	}
	a.text(dot, x+a.px(14), y+a.px(9), 15, false, colAccent)
	a.text(a.ellipsize(title, w-a.px(60), 14, true), x+a.px(40), y+a.px(8), 14, true, colText)
	a.text(a.ellipsize(detail, w-a.px(60), 12, false), x+a.px(40), y+a.px(30), 12, false, colMuted)
	c.OnClick(rect, func(bool) { fn() })
	return y + h + a.px(8)
}

func (a *app) addGameSource(c *ui.Canvas, g *addGame, x, y, w int32) int32 {
	if g.useFolder {
		y = a.heading("The game's folder", x, y)
		bw := int32(0)
		if canPick() {
			bw = a.buttonW("Browse…") + a.px(8)
		}
		c.Field(&g.folder, x, y, w-bw)
		if bw > 0 {
			c.Button("Browse…", x+w-bw+a.px(8), y, ui.ButtonNormal, func() {
				// From the sources folder, where imported discs are.
				start := strings.TrimSpace(g.folder.Text)
				if start == "" {
					start = config.SourcesDirOf(a.cfg).Path
				}
				if p, ok := pickFolder("game's", start); ok {
					g.folder.Set(p)
				}
			})
		}
		y += a.px(40)
		for _, l := range a.wrap("Built in place; doszer init adds a DOSZ.TOML if it has none.", w, 12) {
			a.text(l, x, y, 12, false, colFaint)
			y += a.lineHeight(12, false) + a.px(4)
		}
		return y
	}
	y = a.heading("From a drive", x, y)
	if len(g.drives) == 0 {
		a.text("No CD or floppy drive found.", x, y, 13, false, colMuted)
		y += a.px(28)
	}
	for i, d := range g.drives {
		detail := "No disc"
		if d.floppy {
			detail = "Floppy drive"
		}
		switch {
		case d.disc && d.label != "":
			detail = d.label
		case d.disc && d.floppy:
			detail = "A disk (no label)"
		case d.disc:
			detail = "A disc (no label)"
		}
		idx := i
		y = a.option(c, x, y, w, !g.useFiles && g.drive == i, d.path, detail, func() {
			g.useFiles, g.drive, g.drivePicked = false, idx, true
		})
	}
	if len(g.drives) > 0 {
		// Always there, so choosing files doesn't move what's below;
		// greyed while files are chosen.
		on := !g.useFiles
		tc := colText
		var less, more func()
		if on {
			less, more = func() { g.discs = max(1, g.discs-1) }, func() { g.discs = min(9, g.discs+1) }
		} else {
			tc = colFaint
		}
		a.text("Discs", x+a.px(14), y+a.px(7), 13, false, tc)
		sx := x + a.px(70)
		sx += c.Button("−", sx, y, ui.ButtonNormal, less) + a.px(8)
		a.text(itoa(g.discs), sx+a.px(6), y+a.px(7), 13, true, tc)
		sx += a.px(28)
		c.Button("+", sx, y, ui.ButtonNormal, more)
		y += a.px(40)
	}
	y += a.px(8)
	y = a.heading("From disc image files", x, y)
	y = a.option(c, x, y, w, g.useFiles && !g.useCork, "Image files", "A disc's .cue (with its .bin files), .iso or a .zip holding one, a floppy image, or a game's .zip; one per disc", func() {
		g.useFiles, g.useCork = true, false
	})
	y = a.option(c, x, y, w, g.useCork, "Cork manifest", "Installs the game from its discs by a Cork manifest; no Windows install needed", func() {
		g.useFiles, g.useCork = true, true
	})
	if !g.useFiles {
		return y
	}
	if g.useCork {
		bw := int32(0)
		if canPick() {
			bw = a.buttonW("Browse…") + a.px(8)
		}
		c.Field(&g.cork, x, y, w-bw)
		if bw > 0 {
			c.Button("Browse…", x+w-bw+a.px(8), y, ui.ButtonNormal, func() {
				if paths := pickFiles("Choose the manifest", fileCork); len(paths) > 0 {
					g.cork.Set(paths[0])
				}
			})
		}
		y += a.px(38)
	}
	for i, f := range g.files {
		bw := int32(0)
		if canPick() {
			bw = a.buttonW("Browse…") + a.px(8)
		}
		c.Field(f, x, y, w-bw)
		if bw > 0 {
			idx := i
			c.Button("Browse…", x+w-bw+a.px(8), y, ui.ButtonNormal, func() {
				// One or several: a multi-disc game's discs at once.
				if paths := pickFiles("Choose the discs", fileDisc); len(paths) > 0 {
					g.setFiles(idx, paths)
				}
			})
		}
		y += a.px(38)
	}
	c.Button("Add another disc", x, y, ui.ButtonGhost, func() {
		g.files = append(g.files, &ui.Field{Placeholder: "Disc " + itoa(len(g.files)+1) + "'s .cue"})
		a.focusOn(g.files[len(g.files)-1])
	})
	return y + a.px(40)
}

// setFiles puts paths in the disc list: the first in field i, the rest
// added, then the list sorted by name (Disc 1, Disc 2, ... Disc 10).
func (g *addGame) setFiles(i int, paths []string) {
	g.files[i].Set(paths[0])
	for _, p := range paths[1:] {
		f := &ui.Field{}
		f.Set(p)
		g.files = append(g.files, f)
	}
	g.sortFiles()
}

// addFile adds a disc (a drop), into an empty field if there is one.
func (g *addGame) addFile(p string) {
	for _, f := range g.files {
		if strings.TrimSpace(f.Text) == "" {
			f.Set(p)
			g.sortFiles()
			return
		}
	}
	f := &ui.Field{}
	f.Set(p)
	g.files = append(g.files, f)
	g.sortFiles()
}

// sortFiles orders the discs by file name, numbers by value, empty
// fields last, dropping duplicates.
func (g *addGame) sortFiles() {
	seen := map[string]bool{}
	var full, empty []*ui.Field
	for _, f := range g.files {
		t := strings.TrimSpace(f.Text)
		switch {
		case t == "":
			empty = append(empty, f)
		case !seen[strings.ToLower(t)]:
			seen[strings.ToLower(t)] = true
			full = append(full, f)
		}
	}
	sort.SliceStable(full, func(i, j int) bool {
		return naturalLess(filepath.Base(full[i].Text), filepath.Base(full[j].Text))
	})
	if len(full) > 0 && len(empty) > 0 {
		empty = empty[:0]
	}
	g.files = append(full, empty...)
}

// naturalLess compares names with digit runs by value: "Disc 2" before
// "Disc 10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

func (a *app) addGameOptions(c *ui.Canvas, g *addGame, x, y, w int32) int32 {
	labelW := a.px(150)
	fx, fw := x+labelW, w-labelW
	row := func(label string) {
		a.text(label, x, y+a.px(7), 13, false, colText)
	}
	note := func(s string, c rgba) { // wraps: notes are mostly paths
		for _, l := range a.wrapAny(s, fw, 12) {
			a.text(l, fx, y, 12, false, c)
			y += a.lineHeight(12, false) + a.px(2)
		}
		y += a.px(10)
	}
	dropdown := func(items []string, cur *int) {
		bx, by := fx, y
		label := items[*cur] + " ▼"
		c.Button(label, bx, by, ui.ButtonNormal, func() {
			a.openPopup(bx, by, a.buttonW(label), items, *cur, func(i int) { *cur = i })
		})
		y += a.px(38)
	}

	row("Name")
	c.Field(&g.name, fx, y, fw)
	y += a.px(44)

	if g.hasManifest {
		row("Settings")
		a.text("From its DOSZ.TOML", fx, y+a.px(7), 13, false, colText)
		y += a.px(32)

	} else {
		row("OS")
		var boots []string
		for _, b := range bootChoices {
			boots = append(boots, b.label)
		}
		dropdown(boots, &g.boot)
		y += a.px(6)

		row("CD audio")
		ogg := "Ogg"
		if !haveFFmpeg() {
			ogg = "Ogg (needs ffmpeg)"
		}
		dropdown([]string{ogg, "WAV (lossless)"}, &g.audio)
		y += a.px(4)
	}

	row("ROM folder")
	dests := make([]string, len(g.dests))
	copy(dests, g.dests)
	dropdown(dests, &g.dest)
	if g.useFolder {
		row("Type")
		dropdown([]string{"Game (.dosz)", "Parent (.dosp)"}, &g.kind)
		y += a.px(4)
	}

	out := filepath.Join(g.dests[g.dest], safeName(g.name.Text)+g.ext())
	if a.cfg.Layout.Systems { // the folder waits on init's boot model
		note(filepath.Join("(its system's folder)", filepath.Base(out)), colFaint)
	} else if _, err := os.Stat(out); err == nil && safeName(g.name.Text) != "" {
		note("Replaces "+filepath.Base(out), colShell)
	} else {
		note(filepath.Base(out), colFaint)
	}

	row("Install first")
	c.Checkbox(fx, y, g.install, "", func() { g.install = !g.install })
	y += a.px(44)

	row("Flatten folders")
	c.Checkbox(fx, y, g.flatten, "", func() { g.flatten = !g.flatten })
	y += a.px(44)

	row("Embed shell")
	c.Checkbox(fx, y, g.embed, "", func() { g.embed = !g.embed })
	y += a.px(44)

	srcs := config.SourcesDirOf(a.cfg)
	if g.useFolder {
		return y
	}
	row("Keep source files")
	if srcs.Path == "" {
		a.text("Not kept (doszer isn't set up)", fx, y+a.px(7), 13, false, colMuted)
		y += a.px(38)
	} else {
		c.Checkbox(fx, y, g.keep, "", func() { g.keep = !g.keep })
		y += a.px(38)
		note(filepath.Join(srcs.Path, safeName(g.name.Text)), colFaint)
	}
	return y
}

// addGameStart lists the installed programs to choose from.
func (a *app) addGameStart(c *ui.Canvas, g *addGame, x, y, w, bottom int32) int32 {
	if len(g.candidates) == 0 {
		a.text("No programs found", x, y, 14, true, colText)
		y += a.px(28)
		// install's report says why: what changed where, what it skipped.
		report := g.plan.report
		lh := a.lineHeight(12, false) + a.px(3)
		bh := bottom - y
		a.round(x, y, w, bh, a.px(6), colBackground)
		rows := max(1, int((bh-a.px(12))/lh))
		g.scroll = max(0, min(g.scroll, len(report)-rows))
		end := len(report) - g.scroll
		start := max(0, end-rows)
		ly := y + a.px(6)
		a.pushClip(x, y, w, bh)
		a.scrollbar(x+w-a.px(8), y+a.px(4), bh-a.px(8), start, rows, len(report))
		for i, l := range report {
			if i < start || i >= end {
				a.selHidden("report", l)
				continue
			}
			a.smono("report", l, x+a.px(10), ly, colText)
			ly += lh
		}
		a.popClip()
		return bottom
	}
	if g.windows9x {
		by := bottom - a.px(32)
		c.Checkbox(x, by, g.colors256, "256 colours", func() { g.colors256 = !g.colors256 })
		bottom = by - a.px(8)
	}
	for _, l := range a.wrap("Installed in "+g.plan.src+":", w, 13) {
		a.text(l, x, y, 13, false, colMuted)
		y += a.lineHeight(13, false) + a.px(4)
	}
	y += a.px(8)
	a.pushClip(x, y, w, bottom-y)
	defer a.popClip()
	for i, cd := range g.candidates {
		detail := cd.Target
		if cd.Runs != "" {
			detail += ", runs " + cd.Runs
		}
		if cd.Likely {
			detail += " (likeliest)"
		}
		idx := i
		y = a.option(c, x, y, w, g.choice == i, cd.Path, detail, func() { g.choice = idx })
	}
	return y
}

// addGameFolder lists the folders install's changes span, the biggest
// first (and chosen).
func (a *app) addGameFolder(c *ui.Canvas, g *addGame, x, y, w, bottom int32) int32 {
	a.pushClip(x, y, w, bottom-y)
	defer a.popClip()
	for i, f := range g.retry.Folders {
		idx := i
		detail := itoa(f.Files) + " files, " + size(f.Bytes)
		y = a.option(c, x, y, w, g.choice == i, g.retry.Drive+`\`+f.Name, detail, func() { g.choice = idx })
	}
	return y
}

// haveFFmpeg reports whether ffmpeg, which encodes Ogg Vorbis, is found.
func haveFFmpeg() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// ext is the archive's extension: a parent's .dosp or a game's .dosz.
func (g *addGame) ext() string {
	if g.kind == 1 {
		return repack.ExtParent
	}
	return repack.ExtGame
}

// addGameCorkNext reads the manifest and moves to what it offers.
func (a *app) addGameCorkNext() {
	g := a.add
	path := strings.TrimSpace(g.cork.Text)
	if path == "" {
		a.say("Choose the manifest first", true)
		return
	}
	title, comps, phs, err := corkinstall.Describe(path)
	if err != nil {
		a.say(err.Error(), true)
		return
	}
	g.corkComp, g.corkPh = nil, nil
	for _, c := range comps {
		g.corkComp = append(g.corkComp, corkComp{c.Name, c.Default})
	}
	for _, ph := range phs {
		q := corkPh{Placeholder: ph}
		q.val.Set(ph.Default)
		g.corkPh = append(g.corkPh, q)
	}
	if !g.named {
		if title == "" {
			title = suggestName(path)
		}
		g.name.Set(title)
	}
	g.named, g.page = false, 4
	a.addSync(g)
	a.focusOn(&g.name)
}

// addGameCork asks for the manifest's components and placeholders.
func (a *app) addGameCork(c *ui.Canvas, g *addGame, x, y, w, bottom int32) int32 {
	labelW := a.px(150)
	fx, fw := x+labelW, w-labelW
	a.pushClip(x, y, w, bottom-y)
	defer a.popClip()
	a.text("Name", x, y+a.px(7), 13, false, colText)
	c.Field(&g.name, fx, y, fw)
	y += a.px(44)
	a.text("ROM folder", x, y+a.px(7), 13, false, colText)
	bx, by := fx, y
	label := g.dests[g.dest] + " ▼"
	c.Button(label, bx, by, ui.ButtonNormal, func() {
		a.openPopup(bx, by, a.buttonW(label), g.dests, g.dest, func(i int) { g.dest = i })
	})
	y += a.px(44)
	for i := range g.corkComp {
		cc := &g.corkComp[i]
		if i == 0 {
			a.text("Install", x, y+a.px(7), 13, false, colText)
		}
		c.Checkbox(fx, y, cc.on, cc.name, func() { cc.on = !cc.on })
		y += a.px(34)
	}
	for i := range g.corkPh {
		ph := &g.corkPh[i]
		a.text(a.ellipsize(ph.Name, labelW-a.px(8), 13, false), x, y+a.px(7), 13, false, colText)
		ph.val.Placeholder = ph.Description
		c.Field(&ph.val, fx, y, fw)
		y += a.px(40)
	}
	return y
}

// addGameCorkRun runs doszer make --cork.
func (a *app) addGameCorkRun() {
	g := a.add
	name := safeName(g.name.Text)
	if name == "" {
		a.say("The game needs a name", true)
		return
	}
	fo := flow.Options{Name: g.name.Text, Cork: strings.TrimSpace(g.cork.Text), SystemDir: a.o.SystemDir}
	for _, f := range g.files {
		fo.Files = append(fo.Files, strings.TrimSpace(f.Text))
	}
	for _, c := range g.corkComp {
		if c.on {
			fo.Components = append(fo.Components, c.name)
		}
	}
	if len(g.corkComp) > 0 && len(fo.Components) == 0 {
		a.say("Choose what to install", true)
		return
	}
	for i := range g.corkPh {
		ph := &g.corkPh[i]
		v := strings.TrimSpace(ph.val.Text)
		if v == "" {
			if ph.Default == "" {
				a.say(ph.Name+" needs a value", true)
				return
			}
			continue
		}
		fo.Sets = append(fo.Sets, ph.Name+"="+v)
	}
	plan := &addPlan{name: g.name.Text, root: g.dests[g.dest], file: name + g.ext(), keep: true}
	a.closeAdd(g)
	a.runPlan(plan, flowSteps([]flow.Step{flow.MakeCork(fo, plan.root)}), a.added(plan))
}
