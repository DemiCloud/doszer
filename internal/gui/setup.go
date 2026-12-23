package gui

import (
	"path/filepath"

	"github.com/DemiCloud/DemiGlass/ui"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/env"
)

// setupDialog is the first-run dialog: where doszer keeps its settings,
// saves and games - beside itself (portable), in the user's profile, or
// nowhere.
type setupDialog struct {
	then func() // what the user was doing that needed a configuration
	m    *pageModal
}

// openSetup opens the first-run dialog.
func (a *app) openSetup() { a.openSetupThen(nil) }

// openSetupThen opens the first-run dialog; then runs once doszer is set up.
func (a *app) openSetupThen(then func()) {
	a.closeSetup()
	s := &setupDialog{then: then}
	a.setup = s
	s.m = &pageModal{
		title: "Welcome to doszer",
		size:  ui.Size{W: 672, H: int32(40 + 114*len(setupChoices()))},
		draw:  a.drawSetup,
		event: a.setupEvent,
		onClose: func() {
			if a.setup == s {
				a.setup = nil
			}
		},
	}
	a.openModal(s.m)
}

// closeSetup closes the first-run dialog, if it is open.
func (a *app) closeSetup() {
	if s := a.setup; s != nil {
		a.setup = nil
		s.m.close()
	}
}

// whenSetUp runs fn now if doszer is configured, else after the user
// sets it up in the first-run dialog (not if they choose not to save).
func (a *app) whenSetUp(fn func()) {
	if config.Configured() {
		fn()
		return
	}
	a.openSetupThen(fn)
}

// Setup choices, in the dialog's order (setupChoices).
const (
	setupRetroDECK = iota // user profile over RetroDECK's folders: its settings', else a folder the user picks
	setupPortable
	setupUser
	setupNone
)

// setupChoices are the choices the dialog offers: RetroDECK first when
// its settings name its folders, else after the user profile, its folder
// picked (not offered without a folder picker).
func setupChoices() []int {
	switch {
	case config.RetroDECK().Usable():
		return []int{setupRetroDECK, setupPortable, setupUser, setupNone}
	case canPick():
		return []int{setupPortable, setupUser, setupRetroDECK, setupNone}
	}
	return []int{setupPortable, setupUser, setupNone}
}

// setupEvent is the dialog's keys: 1 to 4 choose, Esc is Don't save.
func (a *app) setupEvent(e ui.Event) bool {
	if e.Kind != ui.EventKey {
		return false
	}
	choices := setupChoices()
	switch sc := e.Key; {
	case sc == scEscape:
		a.setupChoose(setupNone)
	case sc >= sc1 && int(sc-sc1) < len(choices):
		a.setupChoose(choices[sc-sc1])
	default:
		return false
	}
	return true
}

// setupChoose applies a setup choice.
func (a *app) setupChoose(choice int) {
	var then func()
	if a.setup != nil {
		then = a.setup.then
	}
	switch choice {
	case setupPortable:
		dir := config.ExeDir()
		if dir == "" || !config.Writable(dir) {
			a.say("doszer's folder can't be written to, so it can't be portable there", true)
			return
		}
		if _, err := env.Portable(env.PortableOptions{Dir: dir, Settings: config.Default()}); err != nil {
			a.say("Portable setup: "+err.Error(), true)
			return
		}
		a.say("Set up portable in "+dir, false)
	case setupUser, setupRetroDECK:
		setup := config.SetupUser
		if choice == setupRetroDECK {
			rd := config.RetroDECK()
			if !rd.Usable() {
				dir, ok := pickFolder("RetroDECK", "")
				if !ok {
					return
				}
				var err error
				if rd, err = config.RetroDECKFolder(dir); err != nil {
					a.say(err.Error(), true)
					return
				}
			}
			setup = func() (string, error) { return config.SetupRetroDECK(rd) }
		}
		p, err := setup()
		if err != nil {
			a.say("Setup: "+err.Error(), true)
			return
		}
		a.say("Set up: settings in "+p, false)
	default:
		a.closeSetup()
		a.say("Not set up: nothing will be saved", false)
		return
	}
	a.closeSetup()
	a.reload()
	if then != nil {
		then()
	}
}

func (a *app) drawSetup(c *ui.Canvas, r ui.Rect) {
	choices := setupChoices()
	x, w := r.X, r.W
	cardH := a.px(104)
	ty := r.Y
	a.text(a.ellipsize("Where should doszer keep its settings, saves and play time? You can change this later in Settings.", w, 13, false), x, ty, 13, false, colMuted)
	ty += a.lineHeight(13, false) + a.px(22)

	exe := config.ExeDir()
	portableOK := exe != "" && config.Writable(exe)
	user, _ := config.XDGConfigPath()
	userDirs := "Folders for games, systems and saves in "
	if data, err := config.DataDir(); err == nil {
		userDirs += data
	}
	rd := config.RetroDECK()
	rdDirs := "A RetroDECK folder you choose: games in its roms, systems in its bios"
	if rd.Usable() {
		root := rd.Home
		if root == "" {
			root = filepath.Dir(rd.ROMs)
		}
		rdDirs = "Games, systems and saves in RetroDECK's folders: " + root
	}
	type option struct {
		title, line1, line2 string
		ok                  bool
		why                 string
		accent              bool
	}
	all := map[int]option{
		setupRetroDECK: {"RetroDECK (recommended)", "Settings in " + user, rdDirs, true, "", rd.Usable()},
		setupPortable:  {"Portable", "Everything beside doszer, to carry on a USB stick or keep in one folder:", filepath.Join(exe, "{config.toml, roms, system, saves}"), portableOK, "doszer's folder can't be written to", false},
		setupUser:      {"User profile", "Settings in " + user, userDirs, true, "", false},
		setupNone:      {"Don't save", "Try doszer without writing anything: no settings, play time or game saves.", "This question comes back next time.", true, "", false},
	}
	if !rd.Usable() {
		o := all[setupUser]
		o.title, o.accent = "User profile (recommended)", true
		all[setupUser] = o
		o = all[setupRetroDECK]
		o.title = "RetroDECK"
		all[setupRetroDECK] = o
	}
	var options []option
	for _, c := range choices {
		options = append(options, all[c])
	}
	for i, o := range options {
		cx, cw := x, w
		hover := c.Hovered(ui.Rect{X: cx, Y: ty, W: cw, H: cardH})
		bg := colCard
		if hover && o.ok {
			bg = colCardHover
		}
		if o.accent {
			a.outline(cx, ty, cw, cardH, a.px(10), a.px(1), colAccentDark, bg)
		} else {
			a.round(cx, ty, cw, cardH, a.px(10), bg)
		}
		lx := cx + a.px(18)
		ly := ty + a.px(14)
		tc := colText
		if !o.ok {
			tc = colFaint
		}
		a.text(o.title, lx, ly, 15, true, tc)
		ly += a.lineHeight(15, true) + a.px(6)
		bw := a.buttonW("Choose") + a.px(16)
		inner := cw - a.px(36) - bw
		a.text(a.ellipsize(o.line1, inner, 13, false), lx, ly, 13, false, colMuted)
		ly += a.lineHeight(13, false) + a.px(4)
		line2, c2 := o.line2, colFaint
		if !o.ok {
			line2, c2 = o.why, colError
		}
		a.text(a.ellipsize(line2, inner, 12, false), lx, ly, 12, false, c2)

		style := ui.ButtonNormal
		if o.accent {
			style = ui.ButtonAccent
		}
		var fn func()
		if o.ok {
			choice := choices[i]
			fn = func() { a.setupChoose(choice) }
		}
		c.Button("Choose", cx+cw-a.px(18)-a.buttonW("Choose"), ty+(cardH-a.px(32))/2, style, fn)
		ty += cardH + a.px(10)
	}
}

// OpenSetup opens the first-run dialog (Options.Setup).
func (a *app) OpenSetup() { a.openSetup() }
