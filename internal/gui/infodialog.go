package gui

import (
	"archive/zip"
	"fmt"
	"github.com/DemiCloud/DemiGlass/ui"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/info"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/library"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/puredos"
	"github.com/DemiCloud/doszer/internal/wikidata"

	"github.com/pelletier/go-toml/v2"
)

// The Info dialog: what a game's archive holds (info.Read, the same
// report as doszer info), with its icon, and links to its disc's Redump
// page and a MobyGames search for its name. info.Read hashes the whole
// archive, so it reads in the background; the dialog opens at once with
// what the game list already knows.

const infoRegion = "info"

type infoView struct {
	info   *infoDialog
	infoCh chan infoResult
	warmCh chan string // archives whose hashes to cache (warmInfo)
}

// initInfo starts the worker that reads archives the window's own
// commands wrote, one at a time, so info.Read's hash cache has them
// before anyone asks: Info and lint on a just-repacked archive open at
// once instead of hashing it again.
func (a *app) initInfo() {
	a.infoCh = make(chan infoResult, 1)
	a.warmCh = make(chan string, 64)
	go func() {
		for p := range a.warmCh {
			info.Read(p)
		}
	}()
}

// archiveWriters are the doszer commands that write an archive named
// among their arguments.
var archiveWriters = map[string]bool{"build": true, "make": true, "repack": true, "child": true, "convert": true, "set": true}

// warmInfo queues the archives a finished command wrote for the hash
// cache: every .dosz or .dosp among its arguments that exists.
func (a *app) warmInfo(args []string) {
	if len(args) == 0 || !archiveWriters[args[0]] || a.warmCh == nil {
		return
	}
	for _, arg := range args[1:] {
		switch strings.ToLower(path.Ext(arg)) {
		case ".dosz", ".dosp":
			if fi, err := os.Stat(arg); err == nil && fi.Mode().IsRegular() {
				select {
				case a.warmCh <- arg:
				default: // a long queue: the next Info reads it
				}
			}
		}
	}
}

type infoDialog struct {
	g       library.Game
	rep     *info.Report
	err     error
	reading bool
	scroll  int32
	bodyH   int32 // the body's content height, last drawn

	idsLooked bool          // foundIDs has looked
	ids       *manifest.IDs // what it found

	// Find IDs: searching the Wikidata snapshot by hand, for a game whose
	// archive name doesn't match a title exactly.
	finding    bool
	query      ui.Field
	found      []wikidata.Game
	findOnRead bool // open Find IDs once read (screenshots)
	m          *pageModal
}

type infoResult struct {
	path string
	rep  *info.Report
	err  error
}

// openInfo opens the Info dialog on g.
func (a *app) openInfo(g *library.Game) {
	d := &infoDialog{g: *g, reading: true}
	a.info = d
	d.m = &pageModal{
		title: "Info",
		size:  ui.Size{W: 720, H: 480},
		draw:  a.drawInfo,
		event: func(e ui.Event) bool { return a.infoEvent(d, e) },
		onClose: func() {
			if a.info == d {
				a.info = nil
			}
			a.focusOn(nil)
		},
	}
	a.infoButtons(d)
	a.openModal(d.m)
	p := g.Path
	go func() {
		r, err := info.Read(p)
		a.infoCh <- infoResult{p, r, err}
	}()
}

// infoRead takes a finished read, if it is for the dialog still open.
func (a *app) infoRead(r infoResult) {
	if d := a.info; d != nil && d.g.Path == r.path {
		d.rep, d.err, d.reading = r.rep, r.err, false
		if d.findOnRead && d.rep != nil && d.rep.Manifest != nil {
			a.startFind(d)
		}
		a.infoButtons(d)
		a.dirty = true
	}
}

// infoButtons sets the footer: Back while finding IDs; else Save IDs when
// the manifest has none and the built-in Wikidata snapshot has exactly
// one game of this name, or Find IDs… where it can be searched; and Close.
func (a *app) infoButtons(d *infoDialog) {
	var bs []ui.DialogButton
	switch found := d.foundIDs(); {
	case d.finding:
		bs = append(bs, ui.DialogButton{Label: "Back", Default: true, Keep: true, Do: func() { d.finding = false; a.infoButtons(d); a.focusOn(nil) }})
	default:
		if found != nil {
			bs = append(bs, ui.DialogButton{Label: "Save IDs", Keep: true, Do: func() { a.saveIDs(d, *found, "") }})
		} else if d.rep != nil && d.rep.Manifest != nil && len(d.rep.Manifest.IDs.URLs()) == 0 && wikidata.Loaded() {
			bs = append(bs, ui.DialogButton{Label: "Find IDs…", Keep: true, Do: func() { a.startFind(d) }})
		}
		bs = append(bs, ui.DialogButton{Label: "Close", Default: true, Cancel: true})
	}
	d.m.buttons = bs
	if d.m.ud != nil {
		d.m.ud.Right = bs
	}
}

// infoEvent is the page's own events: the wheel scrolls the report, and
// Find IDs takes Esc (back) and Enter (save the first match).
func (a *app) infoEvent(d *infoDialog, e ui.Event) bool {
	switch e.Kind {
	case ui.EventWheel:
		d.scroll = max(0, d.scroll-e.Wheel*a.px(48))
		a.dirty = true
		return true
	case ui.EventKey:
		if !d.finding {
			return false
		}
		switch e.Key {
		case scEscape:
			d.finding = false
			a.infoButtons(d)
			a.focusOn(nil)
			return true
		case scReturn, scKPEnter:
			if len(d.found) > 0 {
				a.saveIDs(d, d.found[0].IDs, d.found[0].Label)
			}
			return true
		}
	}
	return false
}

// startFind opens Find IDs, the search filled with the game's name.
func (a *app) startFind(d *infoDialog) {
	d.finding = true
	a.infoButtons(d)
	d.query = ui.Field{Placeholder: "Title", OnChange: func() { d.found = wikidata.Search(d.query.Text, 30) }}
	d.query.Set(d.rep.Manifest.Name)
	d.found = wikidata.Search(d.query.Text, 30)
	a.focusOn(&d.query)
}

// drawFind draws Find IDs over the body: the search, then each game it
// finds with its year and which sites know it; a click saves its IDs.
func (a *app) drawFind(c *ui.Canvas, d *infoDialog, x, y, w, h int32) {
	c.Field(&d.query, x, y, w)
	y += a.px(44)
	rh := a.px(34)
	if len(d.found) == 0 {
		a.text("No match", x, y+a.px(8), 13, false, colFaint)
		return
	}
	a.pushClip(x, y, w, h-a.px(44))
	defer a.popClip()
	for _, g := range d.found {
		hover := c.Hovered(ui.Rect{X: x, Y: y, W: w, H: rh})
		if hover {
			a.round(x, y, w, rh, a.px(6), colCardHover)
		}
		title := g.Label
		if g.Year > 0 {
			title += " (" + itoa(g.Year) + ")"
		}
		var sites []string
		for _, s := range []string{"MobyGames", "PCGamingWiki", "IGDB"} {
			if g.IDs.URLs()[s] != "" {
				sites = append(sites, s)
			}
		}
		meta := strings.Join(sites, ", ")
		mw := a.textWidth(meta, 12, false)
		a.text(a.ellipsize(title, w-mw-a.px(36), 13, false), x+a.px(10), y+(rh-a.lineHeight(13, false))/2, 13, false, colText)
		a.textRight(meta, x+w-a.px(10), y+(rh-a.lineHeight(12, false))/2, 12, false, colMuted)
		ids, label := g.IDs, g.Label
		c.OnClick(ui.Rect{X: x, Y: y, W: w, H: rh}, func(bool) { a.saveIDs(d, ids, label) })
		y += rh + a.px(2)
	}
}

// mobyGamesURL, pcGamingWikiURL and igdbURL search those sites for a
// game's name: archives record none of their IDs.
func mobyGamesURL(name string) string {
	return "https://www.mobygames.com/search/?q=" + url.QueryEscape(name)
}

func pcGamingWikiURL(name string) string {
	return "https://www.pcgamingwiki.com/w/index.php?search=" + url.QueryEscape(name)
}

func igdbURL(name string) string {
	return "https://www.igdb.com/search?type=1&q=" + url.QueryEscape(name)
}

func (a *app) drawInfo(c *ui.Canvas, r ui.Rect) {
	d := a.info
	if d == nil {
		return
	}
	x, y, w := r.X, r.Y, r.W
	g := &d.g

	// Header: the icon, the name, how it boots, the links.
	is := a.px(96)
	a.drawIcon(g, x, y, is)
	tx, tw := x+is+a.px(18), w-is-a.px(18)
	ty := y
	a.stext(infoRegion, a.ellipsize(g.Name, tw, 18, true), tx, ty, 18, true, colText)
	ty += a.lineHeight(18, true) + a.px(2)
	a.stext(infoRegion, a.ellipsize(g.Rel, tw, 13, false), tx, ty, 13, false, colMuted)
	ty += a.lineHeight(13, false) + a.px(8)
	bx := tx
	label, col := kindLabel(g)
	bx += a.badge(label, col, bx, ty) + a.px(6)
	if osl, bad := a.needBadge(g); osl != "" {
		nc := colMuted
		if bad {
			nc = colError
		}
		bx += a.badge(osl, nc, bx, ty) + a.px(6)
	}
	if g.Err == "" {
		vl, vc := verification(g)
		a.badge(vl, vc, bx, ty)
	}
	ty += a.lineHeight(12, false) + a.px(14)
	if canOpen() {
		lx := tx
		link := func(label string, open func()) {
			lw := a.textWidth(label, 13, false)
			lr := ui.Rect{X: lx, Y: ty, W: lw, H: a.lineHeight(13, false) + a.px(4)}
			lc := colAccent
			if c.Hovered(lr) {
				lc = colText
			}
			a.text(label, lx, ty, 13, false, lc)
			a.fill(lx, ty+a.lineHeight(13, false)-a.px(1), lw, a.px(1), lc)
			c.OnClick(lr, func(bool) { open() })
			lx += lw + a.px(18)
		}
		// Each disc links its own Redump page below; these find the game:
		// its page where the manifest has its [ids], else a search.
		name := g.Name
		var direct map[string]string
		if d.rep != nil && d.rep.Manifest != nil {
			direct = d.rep.Manifest.IDs.URLs()
			if len(direct) == 0 {
				if found := d.foundIDs(); found != nil {
					direct = found.URLs() // the snapshot's match, until saved
				}
			}
		}
		for _, site := range []struct {
			name   string
			search func(string) string
		}{{"MobyGames", mobyGamesURL}, {"PCGamingWiki", pcGamingWikiURL}, {"IGDB", igdbURL}, {"Wikidata", nil}} {
			u := direct[site.name]
			if u == "" && site.search != nil {
				u = site.search(name)
			}
			if u != "" {
				link(site.name, func() { a.open(u) })
			}
		}
	}

	// Body: the report, scrolled.
	top := y + is + a.px(16)
	a.fill(x, top, w, a.px(1), colLine)
	top += a.px(1)
	bottom := r.Y + r.H
	if d.finding {
		a.drawFind(c, d, x, top+a.px(8), w, bottom-top-a.px(8))
		return
	}
	a.pushClip(x, top, w, bottom-top)
	d.scroll = max(0, min(d.scroll, d.bodyH-(bottom-top)))
	rp := a.newReporter(x, top+a.px(8)-d.scroll, w)
	rp.region = infoRegion
	a.infoBody(rp, d)
	d.bodyH = rp.y + d.scroll - top + a.px(8)
	a.popClip()
	if a.foundChanged(d) {
		a.infoButtons(d)
	}
}

// foundChanged reports whether the Save IDs button's presence differs
// from the footer's: foundIDs looks the snapshot up on first use.
func (a *app) foundChanged(d *infoDialog) bool {
	has := false
	for _, b := range d.m.buttons {
		has = has || b.Label == "Save IDs"
	}
	return has != (d.foundIDs() != nil)
}

// foundIDs are the [ids] the Wikidata snapshot has for the game, when its
// manifest has none and exactly one game has its name; else nil. Looked
// up once.
func (d *infoDialog) foundIDs() *manifest.IDs {
	if d.rep == nil || d.rep.Manifest == nil || len(d.rep.Manifest.IDs.URLs()) > 0 {
		return nil
	}
	if !d.idsLooked {
		d.idsLooked = true
		if gs := wikidata.Find(d.rep.Manifest.Name, 0); len(gs) == 1 {
			ids := gs[0].IDs
			d.ids = &ids
		}
	}
	return d.ids
}

// saveIDs writes ids into the archive's manifest (repack --manifest, as
// Edit saves), in the background, and name too unless it is "": the
// title the game was found by. Then the archive's file is renamed after
// it, with the saves that follow its name (library.RenameArchive). An OS
// image game's D: save won't apply to the repacked archive: asked first.
func (a *app) saveIDs(d *infoDialog, ids manifest.IDs, name string) {
	saveDir, _ := install.GameSaveDir(d.g.Path, a.saveDirSetting())
	keeps := func() bool {
		m := *d.rep.Manifest
		m.IDs = ids
		if name != "" {
			m.Name = name
		}
		return sameSizes(d.g.Path, &m, nil)
	}
	if a.staleDSave(d.g.Path, d.g.Name, keeps, func() { a.saveIDs(d, ids, name) }) {
		return
	}
	m := *d.rep.Manifest
	m.IDs = ids
	done := "Saved " + d.g.Name + "'s IDs"
	if name != "" && name != m.Name {
		done = "Saved " + d.g.Name + " as " + name
		m.Name = name
	}
	data, err := toml.Marshal(&m)
	if err == nil {
		_, err = manifest.Parse(data, m.Name)
	}
	if err != nil {
		a.alert("Can't save the IDs", err.Error())
		return
	}
	tmp, err := os.CreateTemp("", "doszer-manifest-*.toml")
	if err != nil {
		a.alert("Can't save the IDs", err.Error())
		return
	}
	tmp.Write(data)
	tmp.Close()
	path, name := d.g.Path, d.g.Name
	d.m.close()
	title := m.Name
	rename := title != d.g.Name && name != ""
	a.runBackground("Saving "+name, path, done, []string{"repack", "--manifest", tmp.Name(), path, path}, func(err error) {
		os.Remove(tmp.Name())
		if err != nil {
			return
		}
		if rename {
			renamed, moved, err := library.RenameArchive(path, title, saveDir, a.stats)
			switch {
			case err != nil:
				a.say("Kept the file name: "+err.Error(), true)
			case renamed != path:
				msg := "Renamed to " + filepath.Base(renamed)
				if len(moved) > 0 {
					msg += ", with " + plural(len(moved), "save")
				}
				a.say(msg, false)
				a.selectAfterScan = renamed
			}
		}
		a.rescan()
	})
}

// infoBody draws the report's sections.
func (a *app) infoBody(rp *reporter, d *infoDialog) {
	g := &d.g
	switch {
	case d.reading:
		rp.line("Reading the archive…", colMuted)
		return
	case d.err != nil:
		rp.line(d.err.Error(), colError)
		return
	}
	r := d.rep
	m := r.Manifest

	rp.heading("Archive")
	rp.row("Size", fmt.Sprintf("%s, %s", size(r.Size), plural(r.Files, "file")), colText)
	if r.Deflated.Files+r.Stored.Files > 0 {
		var parts []string
		if r.Deflated.Files > 0 {
			parts = append(parts, fmt.Sprintf("%d deflated (%s to %s)", r.Deflated.Files, size(r.Deflated.Size), size(r.Deflated.Compressed)))
		}
		if r.Stored.Files > 0 {
			parts = append(parts, fmt.Sprintf("%d stored (%s)", r.Stored.Files, size(r.Stored.Size)))
		}
		rp.row("Compression", strings.Join(parts, ", "), colText)
	}
	rp.row("Modified", g.Modified.Local().Format("Jan 2, 2006 3:04 PM"), colText)
	if m == nil {
		rp.row("Manifest", "none embedded", colError)
	}
	rp.row("SHA-256", r.SHA256, colMuted)

	if p := g.PureDOS; p != nil {
		s := p.Name
		if len(p.Files) > 0 {
			s += fmt.Sprintf(" (%s)", plural(len(p.Files), "file"))
		}
		rp.heading("Identified")
		a.infoLinkRow(rp, "Pure DOS DAT", s, func() { a.open(puredos.RepoURL) })
	}

	rp.heading("Runs on")
	label, _ := kindLabel(g)
	rp.row("Runtime", label, colText)
	if g.Static != "" {
		rp.row("Version", g.Static+", in the archive", colText)
	} else if g.Boot != "" {
		for _, f := range a.files {
			if f.Shell && f.Runtime != nil && strings.EqualFold(f.Name, g.Boot) {
				rp.row("Version", f.Runtime.Label()+", linked", colText)
			}
		}
	}
	if len(r.Parents) > 0 {
		var chain []string
		for _, pa := range r.Parents {
			s := pa.Name
			if !pa.Found {
				s += " (missing)"
			}
			chain = append(chain, s)
		}
		rp.row("Parents", strings.Join(chain, " → "), colText)
	}
	progs := plural(r.Programs, "program")
	if r.Programs > 0 && r.Need.Game.Platform != 0 {
		progs += ", for " + r.Need.String()
	}
	rp.row("Programs", progs, colText)
	if m != nil && m.Boot.Exec != "" {
		rp.row("Starts", m.Boot.Exec, colText)
	}
	var pad []string
	if r.Padmap {
		pad = append(pad, "PADMAP.DBP")
	}
	if r.DOSYML {
		pad = append(pad, "DOS.YML")
	}
	if len(pad) > 0 {
		ports := ""
		if m != nil && len(m.Input.Pad) > 0 {
			ports = ", " + plural(len(m.Input.Pad), "port")
		}
		rp.row("Gamepad", strings.Join(pad, ", ")+ports, colText)
	}
	if r.Icon != "" {
		rp.row("Icon", r.Icon, colText)
	}

	if m != nil {
		rp.heading("VM Settings")
		rp.settings(m.Machine.SettingsWith(r.YMLMachine))
	}
	if r.Runtime != nil {
		rp.heading("Runtime VM Settings")
		rp.settings(r.Runtime.Machine.Settings())
	}

	if len(r.Discs) > 0 {
		rp.heading("Discs")
		for _, disc := range r.Discs {
			tracks := plural(disc.Data, "data track")
			if disc.Audio > 0 {
				format := "Ogg"
				if disc.WAV > 0 {
					format = "WAV"
				}
				tracks += fmt.Sprintf(", %d audio (%s)", disc.Audio, format)
			}
			rp.gap(4)
			rp.text(path.Base(disc.Path), rp.x, rp.w, 13, true, colText)
			rp.row("Tracks", tracks+", "+size(disc.Size), colText)
			media := disc.Media
			if media == nil {
				rp.row("Media", "not identified by a [[source.media]] entry", colFaint)
				continue
			}
			for _, t := range media.Tracks {
				if t.Type != "audio" {
					rp.row("SHA-1", t.SHA1, colMuted)
					break
				}
			}
			if media.RedumpName != "" {
				rn, rl := media.RedumpName, media.Redump
				a.infoLinkRow(rp, "Redump", rn, func() { a.openRedump(rn, rl) })
			} else {
				rp.row("Redump", "no match", colFaint)
			}
		}
	}

	rp.heading("Played")
	last := "Never"
	if !g.LastPlayed.IsZero() {
		last = g.LastPlayed.Local().Format("Jan 2, 2006 3:04 PM")
	}
	rp.row("Last played", last, colText)
	if g.PlayTime > 0 {
		rp.row("Play time", duration(g.PlayTime), colText)
	}

	if m != nil && strings.TrimSpace(m.Notes) != "" {
		rp.heading("Notes")
		rp.line(strings.TrimSpace(m.Notes), colText)
	}
}

// infoLinkRow is a row whose value opens something when clicked (a
// link, underlined), or plain selectable text where nothing can be
// opened.
func (a *app) infoLinkRow(rp *reporter, label, value string, open func()) {
	if !canOpen() {
		rp.row(label, value, colDOS)
		return
	}
	a.stext(rp.region, label, rp.x, rp.y, 13, false, colMuted)
	x := rp.x + rp.labelW()
	v := a.ellipsize(value, rp.w-rp.labelW(), 13, false)
	w := a.textWidth(v, 13, false)
	lr := ui.Rect{X: x, Y: rp.y, W: w, H: rp.lh}
	c := colAccent
	if a.cv.Hovered(lr) {
		c = colText
	}
	a.text(v, x, rp.y, 13, false, c)
	a.fill(x, rp.y+a.lineHeight(13, false)-a.px(1), w, a.px(1), c)
	a.cv.OnClick(lr, func(bool) { open() })
	rp.y += rp.lh
}

// staleDSave asks before a repack of the archive at path would leave an
// OS image game's D: save behind (library.DSaves: its hash and sectors
// belong to the archive's old files, DOSZ.TOML included), and reports
// whether it asked; agreed, retry runs the save again, which then goes
// ahead. Every window action that repacks for a manifest change calls it.
//
// keeps, if not nil, reports that the save keeps every file D: shows the
// same size (sameSizes): a D: save then still applies, and nothing is
// asked.
func (a *app) staleDSave(path, name string, keeps func() bool, retry func()) bool {
	if a.dSaveOK == path {
		a.dSaveOK = ""
		return false
	}
	if keeps != nil && keeps() {
		return false
	}
	saveDir, err := install.GameSaveDir(path, a.saveDirSetting())
	if err != nil {
		return false
	}
	stale := library.DSaves(path, saveDir)
	if len(stale) == 0 {
		return false
	}
	a.confirm("Repack "+name+"?", "Repack", func() {
		a.dSaveOK = path
		retry()
	}, append([]string{"Its D: save will be lost:"}, stale...)...)
	return true
}

// sameSizes reports whether repacking the archive at path with manifest m
// keeps the files D: shows the same size - DOSZ.TOML padded (§8.3) and,
// when dosYML isn't nil, DOS.YML as m generates it over the archive's own
// (§6.8.3) - so an OS image game's D: save, named and laid out by them,
// still applies (DBP_GetSaveFile). Other files are the caller's to keep.
func sameSizes(path string, m *manifest.Manifest, dosYML func(existing []byte) []byte) bool {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer zr.Close()
	var cur, yml *zip.File
	for _, f := range zr.File {
		switch {
		case strings.EqualFold(f.Name, manifest.FileName):
			cur = f
		case strings.EqualFold(f.Name, "DOS.YML"):
			yml = f
		}
	}
	data, err := build.EmbeddedManifest(m, m.Name)
	if err != nil || cur == nil || int64(len(data)) != int64(cur.UncompressedSize64) {
		return false
	}
	if dosYML != nil {
		var existing []byte
		if yml != nil {
			rc, err := yml.Open()
			if err != nil {
				return false
			}
			existing, err = io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return false
			}
		}
		next := dosYML(existing)
		if (yml == nil) != (next == nil) || yml != nil && int64(len(next)) != int64(yml.UncompressedSize64) {
			return false
		}
	}
	return true
}
