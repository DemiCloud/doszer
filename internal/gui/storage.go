package gui

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/library"
	"github.com/DemiCloud/doszer/internal/redump"
	"github.com/DemiCloud/doszer/internal/runlog"
)

// The Library's Sources and Saves: the folders games are built from, and
// the DOSBox Pure saves games keep, so they can be found, followed to
// their game or build, and deleted.

type storeResult struct {
	sourcesDir string
	sources    []library.Source
	saves      []library.Save
}

// storage is the Sources and Saves views' state.
type storage struct {
	sourcesDir    string           // paths.sources (or beside doszer, portable), "" for none
	sources       []library.Source // nil until scanned
	saveFiles     []library.Save
	storeCh       chan storeResult
	storeScanning bool
	srcSel        int
	saveSel       int
	saveGame      string          // Saves shows this game's only (an archive path), "" every save
	saveOpen      map[string]bool // games opened into their files, by saveRow.group
	srcMulti      multiSel
	saveMulti     multiSel
}

func (a *app) initStorage() {
	a.storeCh = make(chan storeResult, 1)
	a.driveCh = make(chan []drive, 4)
	a.saveOpen = map[string]bool{}
}

// rescanStorage reads the sources folder and the games' save folders
// again, in the background: after the games, which the saves are matched
// to.
func (a *app) rescanStorage() {
	if a.storeScanning || a.o.Screenshot != "" && a.list == nil {
		return
	}
	a.storeScanning = true
	srcDir := a.o.SourcesDir
	if srcDir == "" && config.Configured() {
		srcDir = config.SourcesDirOf(a.cfg).Path
	}
	games := append([]library.Game(nil), a.list...)
	configured := a.saveDirSetting()
	go func() {
		r := storeResult{sourcesDir: srcDir}
		if srcDir != "" {
			r.sources, _ = library.Sources(srcDir)
		}
		dirOf := func(p string) string {
			d, _ := install.GameSaveDir(p, configured)
			return d
		}
		// Every folder in the save directories too: the saves of a game's
		// earlier files (another content hash), or of one no longer here.
		extra := []string{configured}
		seen := map[string]bool{}
		for _, g := range games {
			base, flat, err := install.SaveBase(g.Path, configured)
			if base == "" {
				base, _ = config.CacheSaveDir()
			}
			if err != nil || flat || base == "" || seen[base] {
				continue
			}
			seen[base] = true
			extra = append(extra, base)
			es, _ := os.ReadDir(base)
			for _, e := range es {
				if e.IsDir() {
					extra = append(extra, filepath.Join(base, e.Name()))
				}
			}
		}
		r.saves = library.Saves(games, dirOf, extra...)
		if r.sources == nil {
			r.sources = []library.Source{}
		}
		a.storeCh <- r
	}()
}

func (a *app) storageScanned(r storeResult) {
	a.storeScanning = false
	a.sourcesDir, a.sources, a.saveFiles = r.sourcesDir, r.sources, r.saves
	a.srcSel = min(a.srcSel, len(a.sources)-1)
	a.saveSel = max(0, min(a.saveSel, len(a.saveRows())-1))
	a.dirty = true
}

// saveDirSetting is the save folder set for the window: --save-dir,
// else paths.saves, else "" (each game's own, install.GameSaveDir).
func (a *app) saveDirSetting() string {
	if a.o.SaveDir != "" {
		return a.o.SaveDir
	}
	return a.cfg.Paths.Saves
}

// samePath reports whether two paths name the same file, as the system
// compares them.
func samePath(x, y string) bool {
	if x == "" || y == "" {
		return false
	}
	x, y = filepath.Clean(x), filepath.Clean(y)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(x, y)
	}
	return x == y
}

// inSources reports whether p is a folder directly in the sources folder:
// the only folders doszer deletes as sources.
func (a *app) inSources(p string) bool {
	return a.sourcesDir != "" && samePath(filepath.Dir(filepath.Clean(p)), a.sourcesDir)
}

// sourceRun is the newest build-type run from source p, or nil.
func (a *app) sourceRun(p string) *runlog.Report {
	for _, r := range a.runs {
		switch r.Command {
		case "build", "make", "repack":
			if samePath(r.Source, p) {
				return r
			}
		}
	}
	return nil
}

// sourceOf is the source folder game was built from, by the logs, if it
// is still in the sources folder.
func (a *app) sourceOf(game string) string {
	for _, r := range a.runs {
		if r.Command == "build" && samePath(r.Archive, game) && a.inSources(r.Source) {
			if fi, err := os.Stat(r.Source); err == nil && fi.IsDir() {
				return r.Source
			}
		}
	}
	return ""
}

// savesOf are the save files of games.
func (a *app) savesOf(games []string) []library.Save {
	var out []library.Save
	for _, s := range a.saveFiles {
		for _, g := range games {
			if samePath(s.Game, g) {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// shownSaves are the saves the Saves view shows.
func (a *app) shownSaves() []library.Save {
	if a.saveGame == "" {
		return a.saveFiles
	}
	return a.savesOf([]string{a.saveGame})
}

// showSaves shows a game's saves.
func (a *app) showSaves(game string) {
	a.show(pageSaves)
	a.saveGame, a.saveSel = game, 0
	a.saveMulti.clear()
}

// showSource shows the source folder p, selected.
func (a *app) showSource(p string) {
	a.show(pageSources)
	for i, s := range a.sources {
		if samePath(s.Path, p) {
			a.srcSel = i
			a.srcMulti.clear()
		}
	}
}

// --- Sources ---

func (a *app) sourceOrder() []string {
	out := make([]string, len(a.sources))
	for i, s := range a.sources {
		out[i] = s.Path
	}
	return out
}

func (a *app) curSource() string {
	if a.srcSel >= 0 && a.srcSel < len(a.sources) {
		return a.sources[a.srcSel].Path
	}
	return ""
}

func (a *app) storageRowH() int32 { return a.px(72) }

func (a *app) sourcesH() int32 {
	return a.pad() + int32(len(a.sources))*(a.storageRowH()+a.rowGap()) + a.pad()
}

func (a *app) sourcesToolbar(x, y int32) {
	if a.sourcesDir != "" && canOpen() {
		dir := a.sourcesDir
		x += a.cv.Button("Open folder", x, y, ui.ButtonNormal, func() { os.MkdirAll(dir, 0o755); a.open(dir) }) + a.px(4)
	}
	a.cv.Button("Refresh", x, y, ui.ButtonNormal, a.rescanStorage)
}

func (a *app) sourcesStatus() string {
	if a.sourcesDir == "" {
		return "No sources folder"
	}
	var n int64
	for _, s := range a.sources {
		n += s.Size
	}
	return plural(len(a.sources), "source") + ", " + size(n) + "  |  " + a.sourcesDir
}

func (a *app) drawSources() {
	switch {
	case !config.Configured() && a.o.SourcesDir == "":
		a.emptyMessage("No sources", "doszer isn't set up: sources go in a temporary folder, deleted after the build.")
		return
	case a.sources == nil:
		a.emptyMessage("Scanning", a.sourcesDir)
		return
	case len(a.sources) == 0:
		a.emptyMessage("No sources", "Games dumped, imported or installed are kept in "+a.sourcesDir+" until deleted here.")
		return
	}
	ax, ay, aw, ah := a.area()
	p := a.pad()
	rh := a.storageRowH()
	for i := range a.sources {
		s := &a.sources[i]
		x, y, w := ax+p, ay+p+int32(i)*(rh+a.rowGap())-a.scroll[pageSources], aw-2*p
		if y+rh < ay || y > ay+ah {
			continue
		}
		sel := i == a.srcSel
		if a.srcMulti.count() > 1 {
			sel = a.srcMulti.has(s.Path)
		}
		a.card(x, y, w, rh, sel, a.hovered(x, y, w, rh))
		path, idx := s.Path, i
		a.dragItem(&a.srcMulti, a.sourceOrder, path, x, y, w, rh, nil)
		a.clipHit(x, y, w, rh, func(bool) {
			a.srcMulti.click(a.sourceOrder(), path, a.curSource(), a.rightClicking)
			a.srcSel = idx
			a.menuAt = func() { a.sourcesMenu(a.srcMulti.selected(a.sourceOrder(), a.curSource())) }
		})
		is := a.px(44)
		a.initialTile(s.Name, colMuted, x+a.px(14), y+(rh-is)/2, is)
		tx := x + a.px(14) + is + a.px(14)
		right := a.px(220)
		tw := w - (tx - x) - right
		a.text(a.ellipsize(s.Name, tw, 15, true), tx, y+a.px(12), 15, true, colText)
		by := y + a.px(12) + a.lineHeight(15, true) + a.px(6)
		label, c := "Not built", colShell
		if r := a.sourceRun(s.Path); r != nil {
			switch {
			case r.Result == runlog.ResultFailed:
				label, c = "Last build failed", colError
			case r.Archive != "":
				label, c = "Built "+filepath.Base(r.Archive), colDOS
				if _, err := os.Stat(r.Archive); err != nil {
					label, c = "Built "+filepath.Base(r.Archive)+", since removed", colShell
				}
			}
		}
		bx := tx + a.badge(a.ellipsize(label, tw/2, 12, false), c, tx, by) + a.px(8)
		a.text(a.ellipsize(filepath.Base(s.Path), tx+tw-bx, 12, false), bx, by+a.px(3), 12, false, colMuted)
		rx := x + w - a.px(16)
		a.textRight(size(s.Size), rx, y+a.px(14), 13, false, colText)
		a.textRight(plural(s.Files, "file"), rx, y+a.px(36), 12, false, colMuted)
	}
}

// sourcesMenu is the selected source folders' menu.
func (a *app) sourcesMenu(paths []string) {
	if len(paths) == 0 {
		return
	}
	var items []menuItem
	if len(paths) == 1 {
		p := paths[0]
		if canOpen() {
			items = append(items, menuItem{label: "Open folder", fn: func() { a.open(p) }})
		}
		if r := a.sourceRun(p); r != nil {
			id := r.ID
			items = append(items, menuItem{label: "Build log", fn: func() { a.showRun(id) }})
			if g := a.find(r.Archive); g != nil {
				arch := r.Archive
				items = append(items, menuItem{label: "Show the game", fn: func() { a.showGame(arch) }})
			}
		}
		items = append(items, menuItem{label: "-"})
	}
	items = append(items, menuItem{label: "Delete…", fn: func() { a.deleteSources(paths) }})
	a.openMenuItems(a.mx, a.my, items)
}

// deleteSources deletes source folders, once confirmed: the archives
// built from them stay.
func (a *app) deleteSources(paths []string) {
	var ok []string
	var total int64
	for _, p := range paths {
		if !a.inSources(p) {
			continue
		}
		ok = append(ok, p)
		for _, s := range a.sources {
			if samePath(s.Path, p) {
				total += s.Size
			}
		}
	}
	if len(ok) == 0 {
		return
	}
	what := plural(len(ok), "source folder")
	lines := append(names(ok), "", size(total)+", deleted for good. The archives built from them stay.")
	a.confirm("Delete "+what+"?", "Delete", func() {
		a.removeAll(ok, what)
		a.srcMulti.clear()
		a.rescanStorage()
	}, lines...)
}

// removeAll deletes folders, saying how it went; only folders in the
// sources folder.
func (a *app) removeAll(paths []string, what string) {
	var failed []string
	for _, p := range paths {
		if !a.inSources(p) {
			failed = append(failed, p+": not in "+a.sourcesDir)
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			failed = append(failed, err.Error())
		}
	}
	if len(failed) > 0 {
		a.alert("Couldn't delete everything", failed...)
		return
	}
	a.say("Deleted "+what, false)
}

// --- Saves ---

// saveRow is a line of the Saves list: a game's saves together (one
// line for a game with one), or, under an open game, one of its files.
type saveRow struct {
	key   string         // the selection's key: a file's path, or "game:" and the game's key
	group string         // the game's key: its archive, else the content name
	saves []library.Save // a game line's files, newest first; a file line's one
	child bool
}

// saveGroups are the shown saves by game, in the order their newest
// file comes.
func (a *app) saveGroups() []saveRow {
	var out []saveRow
	at := map[string]int{}
	for _, s := range a.shownSaves() {
		g := s.Game
		if g == "" {
			g = "content:" + filepath.Join(filepath.Dir(s.Path), s.Content)
		}
		if i, ok := at[g]; ok {
			out[i].saves = append(out[i].saves, s)
			continue
		}
		at[g] = len(out)
		out = append(out, saveRow{key: "game:" + g, group: g, saves: []library.Save{s}})
	}
	for i := range out {
		slices.SortStableFunc(out[i].saves, func(x, y library.Save) int { return y.Modified.Compare(x.Modified) })
		if len(out[i].saves) == 1 {
			out[i].key = out[i].saves[0].Path
		}
	}
	slices.SortStableFunc(out, func(x, y saveRow) int { return y.saves[0].Modified.Compare(x.saves[0].Modified) })
	return out
}

// saveRows are the list's lines, an open game's files below it.
func (a *app) saveRows() []saveRow {
	var out []saveRow
	for _, g := range a.saveGroups() {
		out = append(out, g)
		if len(g.saves) > 1 && (a.saveOpen[g.group] || a.saveGame != "") {
			for _, s := range g.saves {
				out = append(out, saveRow{key: s.Path, group: g.group, saves: []library.Save{s}, child: true})
			}
		}
	}
	return out
}

func (a *app) saveOrder() []string {
	rows := a.saveRows()
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.key
	}
	return out
}

func (a *app) curSave() string {
	if rows := a.saveRows(); a.saveSel >= 0 && a.saveSel < len(rows) {
		return rows[a.saveSel].key
	}
	return ""
}

// saveFilesOf are the files the selection's keys name: a game line's
// every file.
func (a *app) saveFilesOf(keys []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	groups := a.saveGroups()
	for _, k := range keys {
		if _, ok := strings.CutPrefix(k, "game:"); !ok {
			add(k)
			continue
		}
		for _, g := range groups {
			if g.key == k {
				for _, s := range g.saves {
					add(s.Path)
				}
			}
		}
	}
	return out
}

func (a *app) saveRowH(r saveRow) int32 {
	if r.child {
		return a.logSubH()
	}
	return a.storageRowH()
}

func (a *app) savesH() int32 {
	h := a.pad()
	for _, r := range a.saveRows() {
		h += a.saveRowH(r) + a.rowGap()
	}
	return h + a.pad()
}

func (a *app) savesToolbar(x, y int32) {
	if a.saveGame != "" {
		x += a.cv.Button("All saves", x, y, ui.ButtonNormal, func() { a.saveGame, a.saveSel = "", 0; a.saveMulti.clear() }) + a.px(4)
	}
	a.cv.Button("Refresh", x, y, ui.ButtonNormal, a.rescanStorage)
}

func (a *app) savesStatus() string {
	ss := a.shownSaves()
	var n int64
	orphans := 0
	for _, s := range ss {
		n += s.Size
		if s.Game == "" {
			orphans++
		}
	}
	st := plural(len(ss), "save file") + ", " + size(n)
	if orphans > 0 {
		st += ", " + itoa(orphans) + " without their game"
	}
	if a.saveGame != "" {
		st += "  |  " + a.gameName(a.saveGame)
	}
	return st
}

// gameName is the game at path's name, else its file name.
func (a *app) gameName(path string) string {
	if g := a.find(path); g != nil {
		return g.Name
	}
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func (a *app) drawSaves() {
	ss := a.shownSaves()
	switch {
	case a.sources == nil && a.storeScanning:
		a.emptyMessage("Scanning")
		return
	case len(ss) == 0 && a.saveGame != "":
		a.emptyMessage("No saves", a.gameName(a.saveGame)+" has no save files yet.")
		return
	case len(ss) == 0:
		a.emptyMessage("No saves", "Games keep their DOSBox Pure saves here once played.")
		return
	}
	ax, ay, aw, ah := a.area()
	p := a.pad()
	y := ay + p - a.scroll[pageSaves]
	for i, r := range a.saveRows() {
		h := a.saveRowH(r)
		if y+h >= ay && y <= ay+ah {
			sel := i == a.saveSel
			if a.saveMulti.count() > 1 {
				sel = a.saveMulti.has(r.key)
			}
			a.drawSaveRow(r, i, ax+p, y, aw-2*p, h, sel)
		}
		y += h + a.rowGap()
	}
}

// drawSaveRow draws line i of the Saves list.
func (a *app) drawSaveRow(r saveRow, i int, x, y, w, h int32, sel bool) {
	s := r.saves[0]
	if r.child {
		x, w = x+a.px(24), w-a.px(24)
	}
	a.card(x, y, w, h, sel, a.hovered(x, y, w, h))
	a.dragItem(&a.saveMulti, a.saveOrder, r.key, x, y, w, h, nil)
	a.clipHit(x, y, w, h, func(bool) {
		was := a.curSave() == r.key && a.saveMulti.count() <= 1
		plain := a.saveMulti.click(a.saveOrder(), r.key, a.curSave(), a.rightClicking)
		if plain && was && !r.child && len(r.saves) > 1 && a.saveGame == "" {
			a.saveOpen[r.group] = !a.saveOpen[r.group]
		}
		a.saveSel = i
		a.menuAt = func() { a.savesMenu(a.saveMulti.selected(a.saveOrder(), a.curSave())) }
	})
	rx := x + w - a.px(16)
	if r.child { // one of an open game's files
		tx := x + a.px(14)
		bx := tx + a.badge(s.Kind, colMuted, tx, y+(h-a.lineHeight(12, false))/2-a.px(3)) + a.px(8)
		a.text(a.ellipsize(filepath.Base(s.Path), w-(bx-x)-a.px(260), 12, false), bx, y+(h-a.lineHeight(12, false))/2, 12, false, colMuted)
		a.textRight(s.Modified.Local().Format("Jan 2, 2006 3:04 PM"), rx, y+(h-a.lineHeight(12, false))/2, 12, false, colMuted)
		a.textRight(size(s.Size), rx-a.px(170), y+(h-a.lineHeight(13, false))/2, 13, false, colText)
		return
	}
	is := a.px(44)
	name, c := s.Content, colShell
	if s.Game != "" {
		name, c = a.gameName(s.Game), colDOS
	}
	if g := a.find(s.Game); g != nil {
		a.drawIcon(g, x+a.px(14), y+(h-is)/2, is)
	} else {
		a.initialTile(name, c, x+a.px(14), y+(h-is)/2, is)
	}
	tx := x + a.px(14) + is + a.px(14)
	tw := w - (tx - x) - a.px(220)
	a.text(a.ellipsize(name, tw, 15, true), tx, y+a.px(12), 15, true, colText)
	by := y + a.px(12) + a.lineHeight(15, true) + a.px(6)
	bx := tx
	var total int64
	for _, f := range r.saves {
		total += f.Size
	}
	if len(r.saves) > 1 {
		mark := "►"
		if a.saveOpen[r.group] || a.saveGame != "" {
			mark = "▼"
		}
		a.text(mark, bx, by+a.px(3), 12, false, colMuted)
		bx += a.textWidth(mark, 12, false) + a.px(8)
		seen := map[string]bool{}
		for _, f := range r.saves {
			if !seen[f.Kind] {
				seen[f.Kind] = true
				bx += a.badge(f.Kind, colMuted, bx, by) + a.px(8)
			}
		}
	} else {
		bx += a.badge(s.Kind, colMuted, bx, by) + a.px(8)
	}
	if s.Game == "" {
		bx += a.badge("no game", colShell, bx, by) + a.px(8)
	}
	what := filepath.Base(s.Path)
	if len(r.saves) > 1 {
		what = plural(len(r.saves), "file")
	}
	a.text(a.ellipsize(what, tx+tw-bx, 12, false), bx, by+a.px(3), 12, false, colMuted)
	a.textRight(size(total), rx, y+a.px(14), 13, false, colText)
	a.textRight(s.Modified.Local().Format("Jan 2, 2006 3:04 PM"), rx, y+a.px(36), 12, false, colMuted)
}

// savesMenu is the selected lines' menu.
func (a *app) savesMenu(keys []string) {
	paths := a.saveFilesOf(keys)
	if len(paths) == 0 {
		return
	}
	var items []menuItem
	if len(keys) == 1 {
		game := ""
		for _, s := range a.saveFiles {
			if s.Path == paths[0] {
				game = s.Game
			}
		}
		if game != "" {
			items = append(items, menuItem{label: "Show the game", fn: func() { a.showGame(game) }})
		}
		if canOpen() {
			p := paths[0]
			items = append(items, menuItem{label: "Show in folder", fn: func() { a.showInFolder(p) }})
		}
		items = append(items, menuItem{label: "-"})
	}
	items = append(items, menuItem{label: "Delete…", fn: func() { a.deleteSaves(paths) }})
	a.openMenuItems(a.mx, a.my, items)
}

// deleteSaves deletes save files, once confirmed: the games' progress.
func (a *app) deleteSaves(paths []string) {
	what := plural(len(paths), "save file")
	var total int64
	for _, s := range a.saveFiles {
		for _, p := range paths {
			if s.Path == p {
				total += s.Size
			}
		}
	}
	lines := append(names(paths), "", size(total)+": the games' progress, deleted for good.")
	a.confirm("Delete "+what+"?", "Delete", func() {
		a.removeFiles(paths, what)
		a.saveMulti.clear()
		a.rescanStorage()
	}, lines...)
}

// openRedump opens a disc's Redump page: its recorded link, made a
// redump.info one, else found by its name in the datfile in use.
func (a *app) openRedump(name, link string) {
	if u := redump.NormalizeLink(link); u != "" {
		a.open(u)
		return
	}
	sel, err := redump.Current(a.cfg.Build.RedumpDAT)
	if err != nil || sel == nil {
		a.say("No Redump datfile to find "+name+" in", true)
		return
	}
	if d := sel.DB.ByName(name); d != nil && d.URL() != "" {
		a.open(d.URL())
		return
	}
	a.say(name+": no Redump page in the datfile in use", true)
}
