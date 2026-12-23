package gui

import (
	"github.com/DemiCloud/DemiGlass/ui"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/corkget"
	"github.com/DemiCloud/doszer/internal/env"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/library"
)

// systemFile is a shell or OS image in the system directory, or one that
// games boot and the directory lacks.
type systemFile struct {
	install.SystemFile
	kind, note string   // fixed VHD, dynamic VHD, raw image, shell; doszer's note on it
	missing    bool     // games boot it, the system directory hasn't it
	offer      bool     // Cork, offered for download: no game boots it, the system directory hasn't it
	users      []string // names of the games that boot it
}

type sysResult struct {
	dir   string
	files []systemFile
}

// systems is the Systems page's state.
type systems struct {
	files       []systemFile // nil until scanned
	sysScanning bool
	sysCh       chan sysResult
	sysSel      int
	systemsH    int32

	corkRel   corkget.Release // the newest Cork release, once known
	corkKnown bool
	corkTried bool // looked for the newest release once this session
	corkBusy  bool
	corkCh    chan corkResult
}

// corkResult is the answer to a look at Cork's releases.
type corkResult struct {
	rel    corkget.Release
	err    error
	manual bool // asked for, so said in the status bar
}

func (a *app) initSystems() {
	a.sysCh = make(chan sysResult, 1)
	a.corkCh = make(chan corkResult, 1)
}

// isCork reports whether f is the Cork runtime, or the name Cork's would
// have: games boot "cork/Cork".
func isCork(f *systemFile) bool {
	if f.Runtime != nil {
		return f.Shell && slices.Contains(f.Runtime.Provides, "cork")
	}
	return f.Shell && f.missing && strings.EqualFold(f.Name, "cork/Cork")
}

// checkCork asks GitHub for Cork's newest release in the background.
func (a *app) checkCork(manual bool) {
	if a.corkBusy {
		return
	}
	a.corkBusy = true
	go func() {
		rel, err := corkget.Latest(corkget.Client())
		a.corkCh <- corkResult{rel, err, manual}
	}()
}

func (a *app) corkChecked(r corkResult) {
	a.corkBusy = false
	a.dirty = true
	if r.err != nil {
		if r.manual {
			a.say("Cork: "+r.err.Error(), true)
		}
		return
	}
	a.corkRel, a.corkKnown = r.rel, true
	if r.manual {
		if f := a.corkFile(); f != nil && f.Runtime != nil && !corkget.Newer(f.Runtime.Version, r.rel.Tag) {
			a.say("Cork "+f.Runtime.Version+" is up to date", false)
		}
	}
}

// corkFile is the installed Cork's row, nil when there is none.
func (a *app) corkFile() *systemFile {
	for i := range a.files {
		if f := &a.files[i]; !f.missing && isCork(f) {
			return f
		}
	}
	return nil
}

// corkUpdate reports whether a newer Cork than f's is known.
func (a *app) corkUpdate(f *systemFile) bool {
	return a.corkKnown && f.Runtime != nil && corkget.Newer(f.Runtime.Version, a.corkRel.Tag)
}

// installCork downloads Cork into the system directory: new, or over the
// installed one.
func (a *app) installCork() {
	a.runDoszer("Download Cork", []string{"cork", "--system-dir", a.sysDir.Path}, func(error) {
		a.rescanSystems()
	})
}

// rescanSystems lists the system directory in the background.
func (a *app) rescanSystems() {
	if a.sysScanning {
		return
	}
	dir := a.sysDir.Path
	if dir == "" {
		a.systemsScanned(sysResult{})
		return
	}
	a.sysScanning = true
	go func() {
		var out []systemFile
		for _, f := range install.SystemFiles(dir) {
			s := systemFile{SystemFile: f, kind: "shell"}
			if !f.Shell {
				s.kind, s.note = env.ImageKind(filepath.Join(dir, filepath.FromSlash(f.File)))
			}
			out = append(out, s)
		}
		a.sysCh <- sysResult{dir, out}
	}()
}

func (a *app) systemsScanned(r sysResult) {
	a.sysScanning = false
	if r.dir != a.sysDir.Path {
		a.rescanSystems() // the directory changed while scanning
		return
	}
	files := r.files
	if files == nil {
		files = []systemFile{}
	}
	// Which games boot each, and those no file matches. DOSBox Pure
	// matches boot.os and boot.shell exactly (dosbox_pure_run.h,
	// ReadAutoBoot).
	index := map[string]int{}
	for i, f := range files {
		index[key(f.Name, f.Shell)] = i
	}
	for _, g := range a.list {
		if g.Boot == "" {
			continue
		}
		shell := g.Kind == library.KindShell
		i, ok := index[key(g.Boot, shell)]
		if !ok {
			files = append(files, systemFile{SystemFile: install.SystemFile{Name: g.Boot, Shell: shell}, missing: true})
			i = len(files) - 1
			index[key(g.Boot, shell)] = i
		}
		files[i].users = append(files[i].users, g.Name)
	}
	if a.sysDir.Path != "" && !slices.ContainsFunc(files, func(f systemFile) bool { return isCork(&f) }) {
		files = append(files, systemFile{SystemFile: install.SystemFile{Name: "cork/Cork", Shell: true}, kind: "shell", missing: true, offer: true})
	}
	sort.SliceStable(files, func(i, j int) bool {
		x, y := files[i], files[j]
		if x.gone() != y.gone() {
			return y.gone()
		}
		if x.Shell != y.Shell {
			return y.Shell
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	a.files = files
	a.sysSel = min(a.sysSel, len(files)-1)
	a.dirty = true
}

// gone is a system games boot and the system directory lacks.
func (f *systemFile) gone() bool { return f.missing && !f.offer }

func key(name string, shell bool) string {
	if shell {
		return "S*" + name
	}
	return "O*" + name
}

// hasSystem reports whether the system directory has the shell or image.
func (a *app) hasSystem(name string, shell bool) bool {
	for _, f := range a.files {
		if !f.missing && f.Shell == shell && f.Name == name {
			return true
		}
	}
	return false
}

func (a *app) systemsToolbar(x, y int32) {
	if a.sysDir.Path != "" && canOpen() {
		x += a.cv.Button("Open folder", x, y, ui.ButtonNormal, func() { a.open(a.sysDir.Path) }) + a.px(4)
	}
	a.cv.Button("Refresh", x, y, ui.ButtonNormal, func() { a.rescanSystems() })
}

func (a *app) systemsStatus() string {
	if a.sysDir.Path == "" {
		return "No system folder"
	}
	var shells, images, missing int
	for _, f := range a.files {
		switch {
		case f.offer:
		case f.missing:
			missing++
		case f.Shell:
			shells++
		default:
			images++
		}
	}
	s := plural(images, "image") + ", " + plural(shells, "shell")
	if missing > 0 {
		s += ", " + plural(missing, "missing system")
	}
	return s + "  |  " + a.sysDir.Path + " (" + a.sysDir.From + ")"
}

func (a *app) systemsKey(sc int32) {
	switch sc {
	case scUp:
		a.sysSel = max(0, a.sysSel-1)
	case scDown:
		a.sysSel = min(len(a.files)-1, a.sysSel+1)
	}
}

func (a *app) drawSystems() {
	if a.sysDir.Path == "" {
		a.emptyMessage("No system folder", "DOSBox Pure finds images (.img, .vhd) and shells (.dosz) there.", "Choose one in Settings, or create a system folder beside doszer.")
		a.centerButton("Open Settings", a.openSettings)
		a.systemsH = 0
		return
	}
	if a.files == nil {
		a.emptyMessage("Scanning", a.sysDir.Path)
		return
	}
	if !a.corkTried {
		a.corkTried = true
		a.checkCork(false)
	}
	ax, ay, aw, _ := a.area()
	p := a.pad()
	y := ay + p - a.scroll[pageSystems]
	section := ""
	rowH := a.px(76)
	if len(a.files) == 0 || (len(a.files) == 1 && a.files[0].offer) {
		y = a.heading("Nothing here yet", ax+p, y)
		a.text("Put images (.img, .vhd of at least 7 MB) and shells (.dosz) in "+a.sysDir.Path+".", ax+p, y, 13, false, colMuted)
		y += a.px(30)
	}
	for i := range a.files {
		f := &a.files[i]
		s := "Images"
		switch {
		case f.gone():
			s = "Missing: games boot these, the system folder hasn't them"
		case f.Shell:
			s = "Shells"
		}
		if s != section {
			if section != "" {
				y += a.px(10)
			}
			section = s
			y = a.heading(s, ax+p, y)
		}
		a.drawSystemRow(f, i, ax+p, y, aw-2*p, rowH)
		y += rowH + a.rowGap()
	}
	a.systemsH = y + a.scroll[pageSystems] - ay + p
}

func (a *app) drawSystemRow(f *systemFile, i int, x, y, w, h int32) {
	sel := i == a.sysSel
	sk := key(f.Name, f.Shell)
	if a.sysMulti.count() > 1 {
		sel = a.sysMulti.has(sk)
	}
	a.card(x, y, w, h, sel, a.hovered(x, y, w, h))
	a.dragItem(&a.sysMulti, a.sysOrder, sk, x, y, w, h, nil)
	a.clipHit(x, y, w, h, func(bool) {
		a.sysMulti.click(a.sysOrder(), sk, a.curSys(), a.rightClicking)
		a.sysSel = i
		a.menuAt = func() { a.systemMenu(a.sysMulti.selected(a.sysOrder(), a.curSys())) }
	})

	c := colOS
	if f.missing {
		c = colError
	}
	is := a.px(48)
	a.initialTile(filepath.Base(f.Name), c, x+a.px(14), y+(h-is)/2, is)

	tx := x + a.px(14) + is + a.px(14)
	right := a.px(260)
	tw := w - (tx - x) - right
	ty := y + a.px(12)
	a.text(a.ellipsize(f.Name, tw, 15, true), tx, ty, 15, true, colText)
	ty += a.lineHeight(15, true) + a.px(6)

	bx := tx
	switch {
	case f.offer:
		bx += a.badge("not installed", colMuted, bx, ty) + a.px(6)
	case f.missing:
		bx += a.badge("not found", colError, bx, ty) + a.px(6)
	default:
		bx += a.badge(f.kind+", "+size(f.Size), c, bx, ty) + a.px(6)
		if isCork(f) && f.Runtime.Version != "" {
			bx += a.badge("v"+f.Runtime.Version, c, bx, ty) + a.px(6)
		}
		if isCork(f) && a.corkUpdate(f) {
			bx += a.badge("update: "+a.corkRel.Tag, colAccent, bx, ty) + a.px(6)
		}
	}
	if !f.Shell && f.Name == a.cfg.Defaults.OS {
		bx += a.badge("default OS", colAccent, bx, ty) + a.px(6)
	}
	if f.Shell && f.Name == a.cfg.Defaults.Shell {
		bx += a.badge("default shell", colAccent, bx, ty) + a.px(6)
	}
	for k, v := range a.cfg.Install.OS {
		if !f.Shell && v == f.Name {
			bx += a.badge("install image for "+filepath.Base(k), colShell, bx, ty) + a.px(6)
		}
	}
	if f.note != "" {
		a.text(a.ellipsize(f.note, tx+tw-bx, 12, false), bx, ty+a.px(3), 12, false, colMuted)
	}

	// Right: who uses it, and on the selected row, its action.
	rx := x + w - a.px(16)
	used := "Used by no games"
	switch n := len(f.users); {
	case n == 1:
		used = "Used by " + f.users[0]
	case n > 1:
		used = "Used by " + plural(n, "game")
	}
	// The names go on a second line, which the selected row's buttons
	// would cover; there they replace the count.
	buttons := sel && !f.missing
	if buttons && len(f.users) > 1 {
		used = "Used by " + strings.Join(f.users, ", ")
	}
	a.textRight(a.ellipsize(used, right-a.px(20), 13, false), rx, y+a.px(14), 13, false, colMuted)
	if len(f.users) > 1 && !buttons {
		a.textRight(a.ellipsize(strings.Join(f.users, ", "), right-a.px(20), 12, false), rx, y+a.px(34), 12, false, colFaint)
	}
	by := y + h - a.px(40)
	ax, gap := rx, int32(0)
	if buttons {
		ax = rx - a.buttonW("Prepare…")
		sf := *f
		a.cv.Button("Prepare…", ax, by, ui.ButtonNormal, func() { a.prepare(sf) })
		gap = a.px(8)
	}
	if isCork(f) {
		if x := a.corkButton(f, ax-gap, by, buttons); x != ax-gap {
			ax = x
		}
	}
	if !buttons {
		return
	}
	k, cur, label := "defaults.os", a.cfg.Defaults.OS, "Set as default OS"
	if f.Shell {
		k, cur, label = "defaults.shell", a.cfg.Defaults.Shell, "Set as default shell"
	}
	if cur == f.Name {
		return
	}
	ax -= a.buttonW(label) + a.px(8)
	name := f.Name
	a.cv.Button(label, ax, by, ui.ButtonAccent, func() {
		a.whenSetUp(func() { a.saveKey(k, name) })
	})
}

// prepare asks for an output name, then runs `doszer prepare` on a shell
// or OS image: a game-ready copy beside it, the original untouched.
func (a *app) prepare(f systemFile) {
	in := filepath.Join(a.sysDir.Path, filepath.FromSlash(f.File))
	ext := filepath.Ext(in)
	out := &ui.Field{}
	out.Set(strings.TrimSuffix(filepath.Base(in), ext) + " (games)" + ext)
	kind, what := "os", "image"
	lines := []string{
		"Makes a copy of " + filepath.Base(in) + " that runs a game's WINDOWS.BAT at",
		"startup and shuts Windows down after it (specification §12). The original is",
		"left as it is. The copy's name, in the same folder:",
	}
	if f.Shell {
		kind, what = "shell", "shell"
		lines = []string{
			"Makes a copy of " + filepath.Base(in) + " that runs a game's program and closes",
			"DOSBox Pure after it. The original is left as it is. The copy's name, in the same folder:",
		}
	}
	d := &dialog{title: "Prepare a game-ready " + what, lines: lines, field: out}
	run := func() {
		name := strings.TrimSpace(out.Text)
		if name == "" || strings.ContainsAny(name, `/\`) {
			a.say("Prepare: a file name, without folders", true)
			return
		}
		a.runDoszer("Prepare: "+name, []string{"prepare", kind, in, filepath.Join(filepath.Dir(in), name)}, func(err error) {
			a.rescanSystems()
		})
	}
	out.OnEnter = func() { a.closeDialog(d); run() }
	d.buttons = []dialogButton{{label: "Cancel"}, {label: "Prepare", style: btnAccent, fn: run}}
	a.openDialog(d)
	a.focusOn(out)
}

// saveKey sets one setting in the user config file and reloads.
func (a *app) saveKey(k, v string) {
	p, err := config.UserConfigPath()
	if err == nil {
		if v == "" {
			err = config.Unset(p, k)
		} else {
			err = config.Set(p, k, v)
		}
	}
	if err != nil {
		a.say(err.Error(), true)
		return
	}
	a.say("Saved "+k+" to "+p, false)
	a.reload()
}

// corkButton draws Cork's action left of right: download it when it is
// missing, update it when a later release is known (both always shown),
// else look for one (on the selected row). It returns the button's left
// edge, or right when there is none.
func (a *app) corkButton(f *systemFile, right, y int32, selected bool) int32 {
	label, style, fn := "", ui.ButtonAccent, func() {}
	switch {
	case f.missing:
		label, fn = "Download Cork", a.installCork
		if a.corkKnown {
			label = "Download Cork " + a.corkRel.Tag
		}
	case a.corkUpdate(f):
		label, fn = "Update to "+a.corkRel.Tag, a.installCork
	case selected:
		label, style = "Check for update", ui.ButtonNormal
		fn = func() { a.checkCork(true) }
		if a.corkBusy {
			label, fn = "Checking…", func() {}
		}
	default:
		return right
	}
	if f.missing && a.corkBusy {
		fn = func() {}
	}
	x := right - a.buttonW(label)
	a.cv.Button(label, x, y, style, fn)
	return x
}
