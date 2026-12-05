package gui

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/export"
	"github.com/DemiCloud/doszer/internal/install"
)

// exportOutputs are where Export writes a layout: into its folders, or
// into a new ZIP.
var exportOutputs = []string{"Folder", "ZIP"}

// exportSystems label install.Systems.
var exportSystems = []string{"No Windows", "Windows 3.x", "Windows 9x"}

// exportDialog is Export's form: the layout, folder or ZIP, its folder,
// the games.
type exportDialog struct {
	title     string
	files     []string // the games; nil: every game in the ROM folders
	layout    int      // index into export.Layouts
	toZip     bool     // into a new ZIP (export --zip)
	folders   []field  // a root per layout
	zipDir    field    // the ZIP's folder
	systems   []bool   // by install.Systems
	overwrite bool
	saves     bool // export --saves
	prune     bool // export --delete: folder, every game only
}

// openExport opens Export for files (nil: all games), on the layout and
// folders the last export used, else the folder a layout's frontend's
// settings name (export.Layout.Find).
func (a *app) openExport(title string, files []string) {
	if files == nil && len(a.romDirs) == 0 {
		a.alert("No ROM folder", "Choose where games go first: Tools, Settings.")
		return
	}
	e := &exportDialog{title: title, files: files, toZip: a.exportToZip, folders: make([]field, len(export.Layouts)), systems: make([]bool, len(install.Systems))}
	for i := range e.systems {
		e.systems[i] = true
	}
	for i, l := range export.Layouts {
		if l.Name == a.exportLayout {
			e.layout = i
		}
		dir := a.exportDirs[l.Name]
		if dir == "" {
			if t, err := l.Find(); err == nil && filepath.Dir(t.ROMs) == filepath.Dir(t.BIOS) {
				dir = filepath.Dir(t.ROMs)
			}
		}
		e.folders[i].set(dir)
	}
	e.zipDir.set(a.exportZipDir)
	a.exp, a.focus, a.popup = e, nil, nil
}

// folder is the field of the folder the export writes into.
func (e *exportDialog) folder() *field {
	if e.toZip {
		return &e.zipDir
	}
	return &e.folders[e.layout]
}

// folderOK reports whether the export's folder will do: the layout's
// root (its ROM and BIOS folders there), or any folder for a ZIP.
func (e *exportDialog) folderOK() bool {
	dir := e.folder().text
	if dir == "" {
		return false
	}
	if e.toZip {
		fi, err := os.Stat(dir)
		return err == nil && fi.IsDir()
	}
	_, err := export.Layouts[e.layout].At(dir)
	return err == nil
}

// chosen are the ticked systems, as install.Systems names them.
func (e *exportDialog) chosen() []string {
	var out []string
	for i, on := range e.systems {
		if on {
			out = append(out, install.Systems[i])
		}
	}
	return out
}

func (e *exportDialog) ready() bool { return e.folderOK() && len(e.chosen()) > 0 }

func (a *app) runExport() {
	e := a.exp
	l := export.Layouts[e.layout]
	dir := e.folder().text
	args := []string{"export", "--to", l.Name, "--dir", dir, "--systems", strings.Join(e.chosen(), ",")}
	if e.toZip {
		args = append(args, "--zip")
	}
	if e.overwrite && !e.toZip {
		args = append(args, "--overwrite")
	}
	if e.saves {
		args = append(args, "--saves")
	}
	prune := e.prune && !e.toZip && e.files == nil
	if prune {
		args = append(args, "--delete")
	}
	if e.files == nil {
		args = append(append(args, "--all"), config.DirPaths(a.libDirs)...)
	} else {
		args = append(args, e.files...)
	}
	a.exportLayout, a.exportToZip = l.Name, e.toZip
	if e.toZip {
		a.exportZipDir = dir
	} else {
		if a.exportDirs == nil {
			a.exportDirs = map[string]string{}
		}
		a.exportDirs[l.Name] = dir
	}
	a.saveState()
	run := func() {
		a.exp, a.focus = nil, nil
		a.runDoszer(e.title, args, nil)
	}
	if prune {
		a.confirm("Delete games not in this library?", "Sync", run)
		return
	}
	run()
}

func (a *app) exportKey(sc int32, ctrl bool) {
	if a.focus != nil && sc != scEscape && sc != scReturn && a.focus.key(sc, ctrl) {
		return
	}
	switch sc {
	case scEscape:
		if a.focus != nil {
			a.focus = nil
		} else {
			a.exp = nil
		}
	case scReturn, scKPEnter:
		if a.exp.ready() {
			a.runExport()
		}
	}
}

func (a *app) drawExport() {
	e := a.exp
	if e == nil {
		return
	}
	a.layer = layerModal
	defer func() { a.layer = layerPage }()
	a.fill(0, 0, a.w, a.h, rgba{0, 0, 0, 170})
	a.onClick(0, 0, a.w, a.h, func(bool) { a.focus = nil })
	w, h := min(a.w-a.px(40), a.px(720)), min(a.h-a.px(40), a.px(418))
	x, y := (a.w-w)/2, (a.h-h)/2
	a.round(x-a.px(1), y-a.px(1), w+a.px(2), h+a.px(2), a.px(14), colLine)
	a.round(x, y, w, h, a.px(14), colPopup)
	a.onClick(x, y, w, h, func(bool) { a.focus = nil })
	p := a.px(24)
	a.text(a.ellipsize(e.title, w-2*p, 17, true), x+p, y+p, 17, true, colText)
	fx := x + p + a.px(120)
	fw := x + w - p - fx
	ry := y + p + a.px(48)
	row := func(label string) {
		a.text(label, x+p, ry+a.px(7), 13, false, colText)
	}

	// dropdown draws a dropdown of items at the row, *cur the chosen.
	dropdown := func(items []string, cur int, set func(int)) {
		label := items[cur] + " ▼"
		dx, dy := fx, ry // the closure keeps these
		a.button(label, dx, dy, btnNormal, func() {
			a.openPopup(dx, dy, max(a.buttonW(label), a.px(160)), items, cur, func(i int) { set(i); a.focus = nil })
		})
		ry += a.px(44)
	}
	row("Layout")
	var layouts []string
	for _, l := range export.Layouts {
		layouts = append(layouts, l.Label)
	}
	dropdown(layouts, e.layout, func(i int) { e.layout = i })
	row("Output")
	out := 0
	if e.toZip {
		out = 1
	}
	dropdown(exportOutputs, out, func(i int) { e.toZip = i == 1 })

	l := export.Layouts[e.layout]
	if e.toZip {
		row("ZIP's folder")
	} else {
		row("Folder")
	}
	folder := e.folder()
	bw := a.buttonW("Browse…")
	a.drawField(folder, fx, ry, fw-bw-a.px(8))
	a.button("Browse…", fx+fw-bw, ry, btnNormal, func() {
		title := l.Label
		if e.toZip {
			title = "ZIP's"
		}
		if dir, ok := pickFolder(title, folder.text); ok {
			folder.set(dir)
		}
	})
	ry += a.px(36)
	dir := folder.text
	switch {
	case dir == "":
	case e.toZip && e.folderOK():
		a.text(a.ellipsize(filepath.Base(export.ZipName(dir, time.Now())), fw, 12, false), fx, ry, 12, false, colFaint)
	case e.toZip:
		a.text("No such folder", fx, ry, 12, false, colError)
	case e.folderOK():
		a.text(a.ellipsize(filepath.Join(dir, l.ROMs)+",  "+filepath.Join(dir, l.BIOS), fw, 12, false), fx, ry, 12, false, colFaint)
	default:
		a.text("No "+l.ROMs+" and "+l.BIOS+" folders here", fx, ry, 12, false, colError)
	}
	ry += a.px(30)

	row("Games")
	games := "All games"
	if e.files != nil {
		games = filepath.Base(e.files[0])
	}
	a.text(a.ellipsize(games, fw, 13, false), fx, ry+a.px(7), 13, false, colText)
	ry += a.px(44)

	row("Systems")
	cx := fx
	for i, name := range exportSystems {
		cx += a.checkbox(cx, ry, e.systems[i], name, func() { e.systems[i] = !e.systems[i] }) + a.px(24)
	}
	ry += a.px(44)

	// The options on one row, each explained on hover.
	row("Options")
	ox := fx
	option := func(on bool, label, tip string, fn func()) {
		w := a.checkbox(ox, ry, on, label, fn)
		a.tooltip(ox, ry, w, a.px(32), tip)
		ox += w + a.px(24)
	}
	if !e.toZip { // a ZIP is a new file: nothing to overwrite or delete
		option(e.overwrite, "Overwrite", "Replace changed games", func() { e.overwrite = !e.overwrite })
	}
	option(e.saves, "Saves", "Export save files", func() { e.saves = !e.saves })
	if !e.toZip {
		var toggle func()
		if e.files == nil {
			toggle = func() { e.prune = !e.prune }
		}
		option(e.prune && toggle != nil, "Sync", "Delete games not in this library", toggle)
	}

	by := y + h - p - a.px(32)
	bx := x + w - p - a.buttonW("Export")
	var run func()
	if e.ready() {
		run = a.runExport
	}
	a.button("Export", bx, by, btnAccent, run)
	bx -= a.buttonW("Cancel") + a.px(8)
	a.button("Cancel", bx, by, btnNormal, func() { a.exp, a.focus = nil, nil })
}
