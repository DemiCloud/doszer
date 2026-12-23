// Package gui is doszer's window. Dashboard: the collection at a glance.
// Library: the games under the ROM directory as a list or grid, with
// their icons (DOSZ.ICO), how they boot and how long they've been played
// (choosing one runs it with `doszer run` in a process of its own,
// timed); the parents games share; the shells and OS images in the
// system directory, which games use them and which are missing. Logs:
// the runs doszer recorded, each one's report and history.
// Settings: doszer's configuration, written to its config file. On a
// first run (no config file) it offers to set doszer up portable, in the
// user's profile, or not at all - and an unconfigured doszer writes no
// files of its own.
package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"golang.org/x/image/font"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/gamepad"
	"github.com/DemiCloud/doszer/internal/library"
	"github.com/DemiCloud/doszer/internal/libretro"
	"github.com/DemiCloud/doszer/internal/sdl"
)

// Options say how the window starts. The directories are the command
// line's (--rom-dir, --system-dir, --save-dir): they win over the
// configuration, as for every command.
type Options struct {
	Open                       []string // files and folders to open as if dropped on the window
	ROMDir, SystemDir, SaveDir string
	Layout                     string   // --layout: flat or systems, "" for the configuration's
	Folders                    []string // --folders: the systems' subfolders, nil for the configuration's
	SDL                        []string // SDL2 libraries (builtin.Extract); nil for the system's
	Version                    string   // for the status bar

	// Screenshot, if set, saves the window as a PNG there once the scans
	// are done, then closes it: to see the window without one (tests).
	// The first-run dialog isn't opened unless Setup opens it.
	Screenshot string
	Setup      func(a *App)
	StatsPath  string // play time file instead of config.StatsPath's (tests)
	LogsDir    string // run logs instead of config.LogsDir's (tests)
	SourcesDir string // sources instead of paths.sources (tests)
	Exe        string // the doszer that runs games and commands, instead of this one (tests)
}

// exe is the doszer program games and commands run with.
func (a *app) exe() (string, error) {
	if a.o.Exe != "" {
		return a.o.Exe, nil
	}
	return os.Executable()
}

// App is the window's state, for Options.Setup.
type App = app

type page int

const (
	pageGames page = iota
	pageParents
	pageSystems
	pageDashboard
	pageLogs
	pageSources
	pageSaves
	pages
)

// pageNames name the pages, for window.json and Show.
var pageNames = map[page]string{pageDashboard: "dashboard", pageGames: "games", pageParents: "parents", pageSystems: "systems", pageLogs: "logs", pageSources: "sources", pageSaves: "saves"}

// inLibrary reports whether p is one of the Library tab's views.
func inLibrary(p page) bool {
	return p == pageGames || p == pageParents || p == pageSystems || p == pageSources || p == pageSaves
}

type app struct {
	o     Options
	ui    *ui.App
	cv    *ui.Canvas // the canvas of the frame being drawn
	away  bool       // the window lost focus since the last event
	w, h  int32      // output size in pixels
	scale float64    // logical pixel size in output pixels
	frame int
	dirty bool
	quit  bool

	faces    map[faceKey]font.Face
	icons    map[string]*texture // by archive path; nil: no icon
	aboutTex *texture

	customTitle bool       // the window is borderless: the menu bar is its title bar (titlebar.go)
	title       titleSpans // its interactive parts, for the hit test
	tip         string     // the tooltip under the mouse this frame (tooltip), drawn last
	dSaveOK     string     // an archive whose stale D: save the user agreed to (staleDSave)
	checkTex    *texture

	// What the configuration says now (reload).
	cfg     config.Config
	romDirs []config.Dir
	libDirs []config.Dir // where games are listed: romDirs, or their system subfolders (config.LibraryDirs)
	sysDir  config.Dir

	page      page
	layer     int
	hits      []hit
	clips     []clipRect
	focus     *field
	popup     *popup
	setup     *setupDialog
	add       *addGame
	driveCh   chan []drive // Import's drives with their media (driveMedia)
	edit      *editDialog
	padEd     *padEditor
	padArtTex *texture // the gamepad editor's controller art, for padArtKey
	padArtKey string
	pads      *gamepad.Set // controllers, for the gamepad editor
	// The text area typing goes to (the editor's), and the one under the
	// mouse (the wheel scrolls it).
	focusArea, areaUnderMouse *textArea
	dialog                    *dialog
	jobs                      []*dialog // dialogs whose command is still running
	bgWaiting                 []bgItem  // background jobs waiting their turn
	menuAt                    func()    // the right-click menu of what was clicked last
	rightClicking             bool      // the click being handled is a right click's
	dragRows                  []dragRow // items a drag selection can reach, this frame

	// Several items selected, per list.
	gameMulti, parentMulti, sysMulti, logMulti multiSel

	tsel    textSel
	selHits []selHit
	selText map[string][]string
	selSeps map[string][]string // per region, what goes before each line when copied (selAdd)

	setupDone       bool              // Options.Setup ran
	exportDirs      map[string]string // the root Export last used per layout (window.json)
	exportZipDir    string            // the folder its last ZIP went in
	exportLayout    string            // the layout it last wrote
	exportToZip     bool              // it last wrote a ZIP
	exp             *exportDialog
	padv            *advDialog
	child           *childDialog
	selectAfterScan string // an archive to select once the list is read again
	mx, my          int32
	scroll          [pages]int32   // per page, pixels
	libView         page           // the Library view shown last
	padLayout       int            // the controller the gamepad editor draws (padLayouts; window.json)
	dashboardH      int32          // the Dashboard's height, as last drawn
	parentList      []library.Game // the .dosp archives
	parentSel       int

	games
	systems
	settings
	logs
	storage
	infoView

	running string // archive being played, or ""
	runCh   chan runResult
	message string
	msgErr  bool
	msgAt   time.Time
}

// Run opens the window and returns when it is closed.
func Run(o Options) error {
	if err := libretro.LoadSDL(o.SDL); err != nil {
		return err
	}
	st := loadState()
	// Tall enough for the dashboard without scrolling (menu, toolbar and
	// status bar around it), unless the screen isn't: a Steam Deck's is
	// 800 pixels, less the taskbar.
	minH := min(int32(dashboardHeight()+menuBarH+toolbarH+statusH), 640)
	w, h := int32(1120), max(int32(720), minH)
	if st.Width > 0 && o.Screenshot == "" {
		w, h = st.Width, max(st.Height, minH)
	}
	// On Windows the menu bar is the title bar (titlebar.go); elsewhere
	// the window manager's decorations stay. Screenshots draw it anywhere.
	customTitle := runtime.GOOS == "windows" || o.Screenshot != ""

	a := &app{
		o: o, dirty: true, pads: &gamepad.Set{},
		faces: map[faceKey]font.Face{}, icons: map[string]*texture{},
		runCh: make(chan runResult, 1), selText: map[string][]string{}, selSeps: map[string][]string{},
		customTitle: customTitle,
	}
	for i, l := range padLayouts {
		if l.name == st.PadLayout {
			a.padLayout = i
		}
	}
	a.initGames(st)
	a.initSystems()
	a.initLogs()
	a.initStorage()
	a.initInfo()
	a.libView = pageGames
	// The page shown last, else the Dashboard; screenshots start at Games.
	if o.Screenshot == "" {
		a.page = pageDashboard
		for p, n := range pageNames {
			if n == st.Page {
				a.page = p
			}
		}
		a.focus = nil
		if a.page == pageGames {
			a.focus = &a.search
		}
	}
	a.initSettings()
	defer a.destroy()
	a.reload()
	a.loadPureDOS()
	if !config.Configured() && o.Screenshot == "" {
		a.openSetup()
	}
	for _, p := range o.Open {
		a.drop(p)
	}
	cfg := ui.Config{
		Title: "doszer", Size: ui.Size{W: w, H: h}, MinSize: ui.Size{W: 640, H: minH},
		Root: &root{a}, Borderless: runtime.GOOS == "windows", HitTest: a.titleHit,
		Hidden: o.Screenshot != "",
	}
	if img, err := png.Decode(bytes.NewReader(aboutIcon)); err == nil {
		cfg.Icon = img
	}
	if o.Screenshot != "" {
		return a.shoot(cfg, int(w), int(h))
	}
	pads, stopPads := startPads()
	defer stopPads()
	a.pads = pads
	padApp.Store(a)
	win := ui.New(cfg)
	a.ui = win
	uiApp.Store(win)
	defer uiApp.Store(nil)
	if runtime.GOOS == "windows" {
		roundCorners(win.WindowHandle())
	}
	win.Every(pollEvery, a.poll)
	err := win.Run()
	a.saveState()
	if a.running != "" {
		// The game's process outlives the window; its play time still
		// counts, recorded when it ends.
		a.finished(<-a.runCh)
	}
	return err
}

// shoot saves the window as a PNG once the scans are done, drawn in a
// simulated window.
func (a *app) shoot(cfg ui.Config, w, h int) error {
	sim := ui.NewSim(cfg, w, h)
	defer sim.Close()
	a.ui = sim.App()
	for {
		a.poll()
		sim.Frame()
		if a.scanning || a.sysScanning || a.logsReading || a.storeScanning || (a.info != nil && a.info.reading) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if a.o.Setup != nil && !a.setupDone {
			a.o.Setup(a)
			a.setupDone = true
			continue // the shot shows what the read found
		}
		if len(a.jobs) > 0 {
			time.Sleep(10 * time.Millisecond)
			continue // the shot shows a command's whole output
		}
		sim.Frame()
		return screenshot(sim, a.o.Screenshot)
	}
}

func (a *app) busy() bool { return a.scanning || a.sysScanning || a.running != "" || len(a.jobs) > 0 }

func (a *app) destroy() { a.clearCaches() }

// reload reads the configuration again, after it changed (settings, the
// first-run dialog), rescanning what it moved.
func (a *app) reload() {
	cfg, err := config.Load("")
	if err != nil {
		a.say(err.Error(), true)
	}
	if l, err := config.LayoutOf(cfg.Layout, a.o.Layout, a.o.Folders); err == nil {
		cfg.Layout = l
	}
	a.cfg = cfg
	rom, sys := config.ROMDirsOf(cfg, a.o.ROMDir), config.SystemDirOf(cfg, a.o.SystemDir)
	lib := config.LibraryDirs(cfg.Layout, rom)
	romChanged := strings.Join(config.DirPaths(lib), "\x00") != strings.Join(config.DirPaths(a.libDirs), "\x00") || a.games.list == nil
	sysChanged := sys.Path != a.sysDir.Path || a.systems.files == nil
	a.romDirs, a.libDirs, a.sysDir = rom, lib, sys
	a.loadStats()
	if romChanged {
		a.rescan()
	}
	if sysChanged || romChanged {
		a.rescanSystems()
	}
	a.readLogs()
	a.loadSettings()
	a.dirty = true
}

// say shows a message in the status bar: an error stays until the next
// message, anything else for a few seconds.
func (a *app) say(msg string, isErr bool) {
	a.message, a.msgErr, a.msgAt, a.dirty = msg, isErr, time.Now(), true
}

// screenshot saves the frame the simulated window drew as a PNG.
func screenshot(sim *ui.Sim, path string) error { return sim.PNG(path) }

// Layout, in pixels.
// The window's bars and the pages' padding, in logical pixels.
const (
	menuBarH = 30
	toolbarH = 56
	statusH  = 30
	pagePad  = 14
)

func (a *app) toolbarH() int32 { return a.px(toolbarH) }
func (a *app) statusH() int32  { return a.px(statusH) }
func (a *app) pad() int32      { return a.px(pagePad) }

func (a *app) menuH() int32 { return a.px(menuBarH) }

// area is the page's scrolled rectangle.
func (a *app) area() (x, y, w, h int32) {
	top := a.menuH() + a.toolbarH()
	return 0, top, a.w, a.h - top - a.statusH()
}

// scrollBy scrolls the page, within contentH.
func (a *app) scrollBy(d, contentH int32) {
	_, _, _, h := a.area()
	s := &a.scroll[a.page]
	*s = max(0, min(*s+d, contentH-h))
}

// wheel scrolls what is under the mouse; up is positive.
func (a *app) wheel(w int32) {
	a.dirty = true
	if a.dialog != nil {
		a.dialog.scroll = max(0, a.dialog.scroll+int(w)*3)
	} else if a.info != nil && a.popup == nil {
		a.info.scroll = max(0, a.info.scroll-w*a.px(48))
	} else if t := a.areaUnderMouse; t != nil && a.edit != nil {
		t.top = max(0, min(len(t.lines)-1, t.top-int(w)*3))
		if t.row < t.top {
			t.row = t.top
		}
	} else if a.add != nil && a.add.page == 2 {
		a.add.scroll = max(0, a.add.scroll+int(w)*3)
	} else if pe := a.padEd; pe != nil && a.popup == nil && a.mx >= pe.wheelRect[0] && a.mx < pe.wheelRect[0]+pe.wheelRect[2] && a.my >= pe.wheelRect[1] && a.my < pe.wheelRect[1]+pe.wheelRect[3] {
		pe.wheelTop -= int(w)
	} else if a.page == pageLogs && a.mx >= a.logSplit && a.popup == nil && a.setup == nil && a.add == nil {
		a.scrollLog(-w * a.px(72))
	} else if a.settingsOpen && a.popup == nil {
		a.scrollSettings(-w * a.px(72))
	} else if a.popup == nil && a.setup == nil && a.add == nil {
		a.scrollBy(-w*a.px(72), a.contentH())
	}
}

// mouseDown handles a button press at the mouse: 1 is left, 3 right.
func (a *app) mouseDown(button uint8, clicks int) {
	switch button {
	case 1:
		if h := a.selAt(); h != nil && a.popup == nil {
			a.selStart(h, uint8(clicks))
			return
		}
		if a.popup == nil { // a menu over the selection keeps it
			a.tsel.active = false
		}
		a.click(clicks >= 2)
	case 3:
		if h := a.selAt(); h != nil && a.popup == nil {
			a.selMenu(h)
			return
		}
		a.rightClick()
	}
}

func (a *app) key(sc int32, mod uint16) {
	ctrl := mod&sdl.KmodCtrl != 0
	shiftHeld = mod&sdl.KmodShift != 0
	if ctrl && sc == scC && a.tsel.active {
		a.copyText(a.selected_())
		return
	}
	if a.popup != nil {
		if sc == scEscape {
			a.popup = nil
		}
		return
	}
	if a.dialog != nil {
		if f := a.dialog.field; f != nil && a.focus == f && sc != scEscape && f.key(sc, ctrl) {
			return
		}
		a.dialogKey(sc)
		return
	}
	if a.setup != nil {
		a.setupKey(sc)
		return
	}
	if a.info != nil {
		a.infoKey(sc, ctrl)
		return
	}
	if a.padEd != nil && a.dialog == nil {
		a.padKey(sc, ctrl)
		return
	}
	if a.edit != nil && a.dialog == nil {
		a.editKey(sc, ctrl)
		return
	}
	if a.child != nil && a.dialog == nil {
		if a.popup == nil {
			a.childKey(sc, ctrl)
		}
		return
	}
	if a.padv != nil && a.dialog == nil {
		if a.popup == nil {
			a.advKey(sc, ctrl)
		}
		return
	}
	if a.exp != nil && a.dialog == nil {
		if a.popup == nil {
			a.exportKey(sc, ctrl)
		}
		return
	}
	if a.settingsOpen {
		if a.focus != nil && sc != scEscape && a.focus.key(sc, ctrl) {
			return
		}
		if sc == scEscape {
			if a.focus != nil {
				a.focus = nil
			} else {
				a.closeSettings()
			}
		}
		return
	}
	if a.add != nil {
		if a.focus != nil && sc != scEscape && a.focus.key(sc, ctrl) {
			return
		}
		a.addGameKey(sc)
		return
	}
	switch {
	case ctrl && sc == scN:
		a.openAddGame()
		return
	case ctrl && sc == scQ:
		a.quit = true
		return
	case ctrl && sc == sc1:
		a.show(pageDashboard)
		return
	case ctrl && sc == sc2:
		a.show(a.libView)
		return
	case ctrl && sc == sc3:
		a.show(pageLogs)
		return
	case ctrl && sc == scComma:
		a.openSettings()
		return
	case ctrl && sc == scO:
		a.openFile()
		return
	case ctrl && sc == scB:
		a.openBuildFolder()
		return
	case sc == scF5 || ctrl && sc == scR:
		a.refresh()
		return
	}
	if a.focus != nil && a.focus.key(sc, ctrl) {
		return
	}
	switch a.page {
	case pageGames:
		a.gamesKey(sc, ctrl)
	case pageSystems:
		a.systemsKey(sc)
	case pageParents:
		a.parentsKey(sc)
	case pageLogs:
		a.logsKey(sc, ctrl)
	}
}

// refresh rescans the game folders and the system directory, and reads
// the logs again.
func (a *app) refresh() {
	a.rescan()
	a.rescanSystems()
	a.readLogs()
	a.rescanStorage()
}

// show switches to page p.
func (a *app) show(p page) {
	a.page, a.popup = p, nil
	if inLibrary(p) {
		a.libView = p
	}
	a.focus = nil
	if p == pageGames {
		a.focus = &a.search
	}
}

// contentH is the current page's content height, for scrolling.
func (a *app) contentH() int32 {
	switch a.page {
	case pageSystems:
		return a.systemsH
	case pageParents:
		return a.parentsH()
	case pageDashboard:
		return a.dashboardH
	case pageLogs:
		return a.logsH()
	case pageSources:
		return a.sourcesH()
	case pageSaves:
		return a.savesH()
	}
	return a.gamesH()
}

// render draws a frame, without presenting it.
func (a *app) render() {
	a.frame++
	a.dirty = false
	a.hits = a.hits[:0]
	a.selHits = a.selHits[:0]
	a.dragRows = a.dragRows[:0]
	a.areaUnderMouse = nil
	clear(a.selText)
	clear(a.selSeps)
	a.layer = layerPage
	a.fill(0, 0, a.w, a.h, colBackground)

	ax, ay, aw, ah := a.area()
	a.pushClip(ax, ay, aw, ah)
	switch a.page {
	case pageGames:
		a.drawGames()
	case pageSystems:
		a.drawSystems()
	case pageParents:
		a.drawParents()
	case pageDashboard:
		a.drawDashboard()
	case pageLogs:
		a.drawLogs()
	case pageSources:
		a.drawSources()
	case pageSaves:
		a.drawSaves()
	}
	a.popClip()
	a.drawToolbar()
	a.drawStatus()
	a.drawSettingsDialog()
	a.drawEditor()
	a.drawPadEditor()
	a.drawExport()
	a.drawPlayAdv()
	a.drawChild()
	a.drawSetup()
	a.drawAddGame()
	a.drawInfo()
	a.drawDialog()
	a.drawPopup()
	a.drawTooltip()
}

func (a *app) drawToolbar() {
	a.drawMenuBar()
	mh, th := a.menuH(), a.toolbarH()
	a.fill(0, mh, a.w, th, colToolbar)
	a.fill(0, mh+th-a.px(1), a.w, a.px(1), colLine)
	p := a.pad()
	y := mh + (th-a.px(32))/2
	x := p
	tab := func(label string, on bool, pg page) {
		style := btnNormal
		if on {
			style = btnOn
		}
		x += a.button(label, x, y, style, func() { a.show(pg); a.refresh() }) + a.px(4)
	}
	sep := func() {
		x += a.px(16)
		a.fill(x-a.px(8), y+a.px(6), a.px(1), a.px(20), colLine)
	}
	tab("Dashboard", a.page == pageDashboard, pageDashboard)
	tab("Library", inLibrary(a.page), a.libView)
	tab("Logs", a.page == pageLogs, pageLogs)
	sep()
	if inLibrary(a.page) {
		// The Library's views, as one control: labels of fixed width.
		for _, v := range []struct {
			label string
			pg    page
		}{{"Games", pageGames}, {"Parents", pageParents}, {"Runtimes", pageSystems}, {"Sources", pageSources}, {"Saves", pageSaves}} {
			style := btnNormal
			if a.page == v.pg {
				style = btnOn
			}
			pg := v.pg
			x += a.button(v.label, x, y, style, func() { a.show(pg) }) + a.px(2)
		}
		x += a.px(2)
		sep()
	}
	switch a.page {
	case pageGames:
		a.gamesToolbar(x, y)
	case pageSystems:
		a.systemsToolbar(x, y)
	case pageParents:
		a.parentsToolbar(x, y)
	case pageLogs:
		a.logsToolbar(x, y)
	case pageSources:
		a.sourcesToolbar(x, y)
	case pageSaves:
		a.savesToolbar(x, y)
	}
}

func (a *app) drawStatus() {
	sh := a.statusH()
	y := a.h - sh
	a.fill(0, y, a.w, sh, colToolbar)
	a.fill(0, y, a.w, a.px(1), colLine)
	p := a.pad()
	lh := a.lineHeight(12, false)
	ty := y + (sh-lh)/2

	var left string
	switch a.page {
	case pageGames:
		left = a.gamesStatus()
	case pageSystems:
		left = a.systemsStatus()
	case pageParents:
		left = plural(len(a.parentList), "parent")
	case pageDashboard:
		left = a.dashboardStatus()
	case pageLogs:
		left = a.logsStatus()
	case pageSources:
		left = a.sourcesStatus()
	case pageSaves:
		left = a.savesStatus()
	}
	x := p + a.text(a.ellipsize(left, a.w/2, 12, false), p, ty, 12, false, colMuted)

	right, rc := "", colFaint
	switch {
	case a.running != "":
		name := filepath.Base(a.running)
		if g := a.find(a.running); g != nil {
			name = g.Name
		}
		right, rc = "Playing "+name+spinner(a.frame), colAccent
	case a.backgroundStatus() != "":
		right, rc = a.backgroundStatus()+spinner(a.frame), colAccent
	case a.message != "":
		right, rc = a.message, colMuted
		if a.msgErr {
			rc = colError
		}
	case a.scanning || a.sysScanning:
		right, rc = "Scanning"+spinner(a.frame), colAccent
	default:
		right = "doszer " + a.o.Version
		switch {
		case config.Portable():
			right += " (portable)"
		case !config.Configured():
			right += " (not set up: nothing is saved)"
		}
	}
	full := right
	right = a.ellipsize(right, a.w-x-3*p, 12, false)
	a.textRight(right, a.w-p, ty, 12, false, rc)
	if right != full && a.message != "" && full == a.message {
		// Cut short: a click shows it whole.
		rw := a.textWidth(right, 12, false)
		title := "Message"
		if a.msgErr {
			title = "Error"
		}
		a.onClick(a.w-p-rw, y, rw, sh, func(bool) { a.alert(title, a.wrap(full, a.px(520), 13)...) })
	}
}

// emptyMessage draws a centred title and lines in the page area.
func (a *app) emptyMessage(title string, lines ...string) {
	ax, ay, aw, ah := a.area()
	lh := a.lineHeight(14, false) + a.px(6)
	y := ay + (ah-int32(len(lines)+1)*lh)/2
	w := a.textWidth(title, 16, true)
	a.text(title, ax+(aw-w)/2, y, 16, true, colText)
	y += lh + a.px(4)
	for _, l := range lines {
		w := a.textWidth(l, 14, false)
		a.text(l, ax+(aw-w)/2, y, 14, false, colMuted)
		y += lh
	}
}

// heading draws a section title and returns the y below it.
func (a *app) heading(title string, x, y int32) int32 {
	a.text(title, x, y, 15, true, colText)
	return y + a.lineHeight(15, true) + a.px(8)
}

// guiState is what the window remembers between runs, beside the play
// time file.
type guiState struct {
	Width        int32             `json:"width,omitempty"`
	Height       int32             `json:"height,omitempty"`
	Grid         bool              `json:"grid,omitempty"`
	Sort         string            `json:"sort,omitempty"`
	ExportDirs   map[string]string `json:"export_dirs,omitempty"`   // the root Export last used, per layout
	ExportZip    string            `json:"export_zip,omitempty"`    // the folder its last ZIP went in
	ExportLayout string            `json:"export_layout,omitempty"` // the layout it last wrote
	ExportToZip  bool              `json:"export_to_zip,omitempty"` // it last wrote a ZIP
	Page         string            `json:"page,omitempty"`          // the page shown last
	PadLayout    string            `json:"pad_layout,omitempty"`    // the controller the gamepad editor draws
}

func statePath() string {
	dir, err := config.StateDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "window.json")
}

func loadState() guiState {
	var st guiState
	if p := statePath(); p != "" {
		if data, err := os.ReadFile(p); err == nil {
			json.Unmarshal(data, &st)
		}
	}
	return st
}

// saveState writes the window's state, but only where doszer is set up:
// a user who chose not to save gets no files.
func (a *app) saveState() {
	if a.o.Screenshot != "" || !config.Configured() {
		return
	}
	p := statePath()
	if p == "" {
		return
	}
	sz := a.ui.Size()
	ww, wh := sz.W, sz.H
	data, _ := json.MarshalIndent(guiState{Width: ww, Height: wh, Grid: a.grid, Sort: a.sort.String(), ExportDirs: a.exportDirs, ExportZip: a.exportZipDir, ExportLayout: a.exportLayout, ExportToZip: a.exportToZip, Page: pageNames[a.page], PadLayout: padLayouts[min(a.padLayout, len(padLayouts)-1)].name}, "", "  ")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, append(data, '\n'), 0o644)
}

// loadStats opens the play time file where the configuration now says;
// unconfigured, play time is kept for the session only.
func (a *app) loadStats() {
	p := a.o.StatsPath
	if p == "" && config.Configured() {
		var err error
		if p, err = config.StatsPath(); err != nil {
			a.say("play time: "+err.Error(), true)
		}
	}
	s, err := library.LoadStats(p, config.DirPaths(a.romDirs))
	if err != nil {
		a.say("play time: "+err.Error(), true)
	}
	a.stats = s
}

func spinner(frame int) string {
	return [...]string{"   ", ".  ", ".. ", "..."}[(frame/3)%4]
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// duration formats a play time: "45s", "12m", "3h 05m".
func duration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}
