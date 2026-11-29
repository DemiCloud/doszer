package gui

import (
	"math"
	"os"
	"strings"

	"unsafe"

	"github.com/pelletier/go-toml/v2"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/gamepad"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/library"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/padmap"
	"github.com/DemiCloud/doszer/internal/repack"
	"github.com/DemiCloud/doszer/internal/sdl"
)

// The gamepad editor: a game's [[input.pad]] (spec §5.9), a port at a
// time, on a drawn controller - each control's binding, its actions
// picked from DOSBox Pure's and its label typed - and the action wheel's
// items. Saved as Edit saves: doszer repack --manifest.

type padEditor struct {
	path, name string
	m          *manifest.Manifest
	pads       []padmap.Pad // ports, being edited
	port       int
	sel        string // the control being edited, or "wheel" (wheelSel its item)
	wheelSel   int
	binding    field // the selected binding's actions, "+"-joined
	label      field // and its label
	saved      []padmap.Pad
	savedFrom  string // where the save's mapping is, "" if there's none
	changed    bool
	device     *gamepad.Pad // the controller shown live: the last pressed, else the first
	capture    bool         // Press key: the next key pressed is added as an action
	refocus    bool         // give the binding field focus back at the next draw
	wheelTop   int          // the wheel list's first row shown
	wheelSeen  int          // the item last scrolled into view
	wheelRect  [4]int32     // the wheel list, for the mouse wheel
	preview    bool         // the wheel's preview is open
}

// livePad is the controller whose presses the editor shows, or nil.
func (a *app) livePad(e *padEditor) *gamepad.Pad {
	if a.pads == nil {
		return nil
	}
	for _, p := range a.pads.Pads {
		if p == e.device {
			return p
		}
	}
	return a.pads.Port(0)
}

// padLayout is a controller to draw the RetroPad's controls as: the
// labels its buttons carry and where they are (fractions of the drawing),
// and its inert parts (a Steam Controller's trackpads). b, a, y, x are
// the RetroPad's bottom, right, left and top face buttons whatever the
// controller calls them.
type padLayout struct {
	name    string
	glyphs  map[string]string
	pos     map[string][2]float64
	inert   [][4]float64  // x, y (centre), w, h
	shape   padShape      // the body's outline
	aspect  float64       // the drawing's height over its width
	logo    [3]float64    // the Xbox or Steam button: x, y, radius (of the width); drawn, not mapped
	bumpers [2][2]float64 // each bumper's left and right edge, under the triggers
}

var xboxGlyphs = map[string]string{
	"b": "A", "a": "B", "y": "X", "x": "Y",
	"l": "LB", "r": "RB", "l2": "LT", "r2": "RT", "l3": "LS", "r3": "RS",
	"select": "View", "start": "Menu",
	"up": "↑", "down": "↓", "left": "←", "right": "→",
	"lstick_up": "↑", "lstick_down": "↓", "lstick_left": "←", "lstick_right": "→",
	"rstick_up": "↑", "rstick_down": "↓", "rstick_left": "←", "rstick_right": "→",
}

// bodyTop is where a controller's body starts in its drawing: the
// strip above is for the triggers, behind the bumpers.
const bodyTop = 0.18

// by turns a y measured on the controller's body (0 its top, 1 its
// bottom) into the drawing's.
func by(y float64) float64 { return bodyTop + (1-bodyTop)*y }

// layoutAt places the controls, as fractions of a drawing aspect (its
// height over its width) tall: triggers and bumpers at bumper, the rest
// at their centres; offsets are fractions of the width, made the same
// length up and down.
func layoutAt(aspect float64, bumper [2]float64, lstick, rstick, dpad, face, view, menu [2]float64, stickR, dpadR, faceR float64) map[string][2]float64 {
	p := map[string][2]float64{
		"l": bumper, "l2": {bumper[0], bumper[1] - 0.09},
		"r": {1 - bumper[0], bumper[1]}, "r2": {1 - bumper[0], bumper[1] - 0.09},
		"select": view, "start": menu,
	}
	cross := func(c [2]float64, d float64, up, down, left, right, mid string) {
		dy := d / aspect
		p[up] = [2]float64{c[0], c[1] - dy}
		p[down] = [2]float64{c[0], c[1] + dy}
		p[left] = [2]float64{c[0] - d, c[1]}
		p[right] = [2]float64{c[0] + d, c[1]}
		if mid != "" {
			p[mid] = c
		}
	}
	cross(lstick, stickR, "lstick_up", "lstick_down", "lstick_left", "lstick_right", "l3")
	cross(rstick, stickR, "rstick_up", "rstick_down", "rstick_left", "rstick_right", "r3")
	cross(dpad, dpadR, "up", "down", "left", "right", "")
	cross(face, faceR, "x", "b", "y", "a", "")
	return p
}

// Measured from photographs of the controllers: positions on the body,
// as fractions of its width and height.
var (
	xboxAspect  = 0.753 / (1 - bodyTop)
	steamAspect = 0.683 / (1 - bodyTop)
)

// padLayouts are the controllers the editor draws; the first is the
// default.
var padLayouts = []padLayout{
	{
		name: "Xbox", glyphs: xboxGlyphs, shape: xboxShape, aspect: xboxAspect,
		pos: layoutAt(xboxAspect, [2]float64{0.25, 0.20},
			[2]float64{0.235, by(0.315)}, [2]float64{0.635, by(0.505)}, [2]float64{0.365, by(0.515)},
			[2]float64{0.765, by(0.315)}, [2]float64{0.43, by(0.30)}, [2]float64{0.57, by(0.30)},
			0.074, 0.05, 0.058),
		logo:    [3]float64{0.50, by(0.175), 0.034},
		bumpers: [2][2]float64{{0.12, 0.40}, {0.60, 0.88}},
	},
	{
		name: "Steam Controller", glyphs: xboxGlyphs, shape: steamShape, aspect: steamAspect,
		pos: layoutAt(steamAspect, [2]float64{0.21, 0.15},
			[2]float64{0.365, by(0.27)}, [2]float64{0.635, by(0.27)}, [2]float64{0.165, by(0.27)},
			[2]float64{0.835, by(0.27)}, [2]float64{0.27, by(0.10)}, [2]float64{0.73, by(0.10)},
			0.062, 0.042, 0.05),
		inert:   [][4]float64{{0.322, by(0.60), 0.233, 0.28 * (1 - bodyTop)}, {0.678, by(0.60), 0.233, 0.28 * (1 - bodyTop)}},
		logo:    [3]float64{0.50, by(0.10), 0.03},
		bumpers: [2][2]float64{{0.08, 0.34}, {0.66, 0.92}},
	},
}

// faceColours are an Xbox controller's face letters' colours.
var faceColours = map[string]rgba{
	"A": {110, 200, 110, 255}, "B": {235, 95, 85, 255}, "X": {90, 150, 245, 255}, "Y": {240, 200, 70, 255},
}

// padGroups are the controls the side lists show, by side and group, in
// the order the controller has them.
var padGroups = [2][]struct {
	title string
	keys  []string
}{
	{
		{"Left", []string{"l2", "l"}},
		{"Left stick", []string{"l3", "lstick_up", "lstick_down", "lstick_left", "lstick_right"}},
		{"D-pad", []string{"up", "down", "left", "right"}},
	},
	{
		{"Right", []string{"r2", "r"}},
		{"Face buttons", []string{"x", "y", "a", "b"}},
		{"Right stick", []string{"r3", "rstick_up", "rstick_down", "rstick_left", "rstick_right"}},
		{"Menu buttons", []string{"select", "start"}},
	},
}

// padRowName is a control's name in its group: a direction, Click, or
// what the controller calls it.
func padRowName(l *padLayout, key string) string {
	switch {
	case strings.HasSuffix(key, "_up") || key == "up":
		return "Up"
	case strings.HasSuffix(key, "_down") || key == "down":
		return "Down"
	case strings.HasSuffix(key, "_left") || key == "left":
		return "Left"
	case strings.HasSuffix(key, "_right") || key == "right":
		return "Right"
	case key == "l3" || key == "r3":
		return "Click (" + l.glyphs[key] + ")"
	}
	return l.glyphs[key]
}

// padTitle is a control's name as the controller has it: "A", "LT",
// "Left stick ↑".
func padTitle(l *padLayout, key string) string {
	g := l.glyphs[key]
	switch {
	case strings.HasPrefix(key, "lstick_"):
		return "Left stick " + g
	case strings.HasPrefix(key, "rstick_"):
		return "Right stick " + g
	case key == "up" || key == "down" || key == "left" || key == "right":
		return "D-pad " + g
	}
	return g
}

// actionGroups are DOSBox Pure's actions (spec §5.9) as the Add action
// menu offers them.
var actionGroups = []struct {
	name string
	sub  []struct {
		name    string
		actions []string
	}
}{
	{"Keyboard", []struct {
		name    string
		actions []string
	}{
		{"Letters A-M", strings.Fields("a b c d e f g h i j k l m")},
		{"Letters N-Z", strings.Fields("n o p q r s t u v w x y z")},
		{"Digits", strings.Fields("1 2 3 4 5 6 7 8 9 0")},
		{"Function keys", strings.Fields("f1 f2 f3 f4 f5 f6 f7 f8 f9 f10 f11 f12")},
		{"Editing and arrows", strings.Fields("esc tab backspace enter space insert delete home end pageup pagedown up down left right")},
		{"Modifiers", strings.Fields("leftshift rightshift leftctrl rightctrl leftalt rightalt capslock numlock scrolllock")},
		{"Symbols", strings.Fields("grave minus equals leftbracket rightbracket backslash semicolon quote comma period slash extra_lt_gt printscreen pause")},
		{"Keypad", strings.Fields("kp0 kp1 kp2 kp3 kp4 kp5 kp6 kp7 kp8 kp9 kpdivide kpmultiply kpminus kpplus kpenter kpperiod")},
	}},
	{"Mouse", []struct {
		name    string
		actions []string
	}{{"", strings.Fields("mouse_left_click mouse_right_click mouse_middle_click mouse_move_up mouse_move_down mouse_move_left mouse_move_right mouse_speed_up mouse_speed_down")}}},
	{"Joystick", []struct {
		name    string
		actions []string
	}{{"", strings.Fields("joy_button1 joy_button2 joy_button3 joy_button4 joy_up joy_down joy_left joy_right joy_hat_up joy_hat_down joy_hat_left joy_hat_right joy_2_up joy_2_down joy_2_left joy_2_right")}}},
	{"DOSBox Pure", []struct {
		name    string
		actions []string
	}{{"", strings.Fields("menu wheel hold_port1 hold_port2 hold_port3 hold_port4")}}},
}

// openPadEditor opens the gamepad editor on a game's archive.
func (a *app) openPadEditor(g *library.Game) {
	if a.saving(g.Path) {
		a.say("Still saving "+g.Name, false)
		return
	}
	data, _, err := repack.EmbeddedManifest(g.Path)
	if err != nil {
		a.alert("Can't edit "+g.Name+"'s gamepad mapping", err.Error())
		return
	}
	stem := strings.TrimSuffix(g.Rel, ".dosz")
	m, err := manifest.Parse(data, stem)
	if err != nil {
		a.alert("Can't edit "+g.Name+"'s gamepad mapping", err.Error())
		return
	}
	e := &padEditor{path: g.Path, name: g.Name, m: m, pads: m.Pads(), sel: "b"}
	if len(e.pads) == 0 {
		e.pads = []padmap.Pad{{Controls: map[string]string{}}}
	}
	for i := range e.pads {
		if e.pads[i].Controls == nil {
			e.pads[i].Controls = map[string]string{}
		}
	}
	// The mapping DOSBox Pure's Controller Mapper saved, to take over.
	if dir, err := install.GameSaveDir(g.Path, a.saveDirSetting()); err == nil {
		if raw, where, err := install.SavedPadmap(g.Path, dir); err == nil {
			if pads, err := padmap.DecodePADMAP(raw); err == nil {
				e.saved, e.savedFrom = padmap.Label(pads, m.Pads()...), where
			}
		}
	}
	a.padEd = e
	a.selectPadControl(e, "b")
}

// cur is the port being edited.
func (e *padEditor) cur() *padmap.Pad { return &e.pads[e.port] }

// selectPadControl makes key (a control, or "wheel") the one edited.
func (a *app) selectPadControl(e *padEditor, key string) {
	e.sel, e.capture = key, false
	text := ""
	if key == "wheel" {
		if e.wheelSel < len(e.cur().Wheel) {
			text = e.cur().Wheel[e.wheelSel]
		}
	} else {
		text = e.cur().Controls[key]
	}
	keys, label, _ := strings.Cut(strings.TrimSpace(text), " ")
	e.binding = field{placeholder: "action+action", onChange: func() { a.padBindingChanged(e) }}
	e.binding.set(keys)
	e.label = field{placeholder: "Label", onChange: func() { a.padBindingChanged(e) }}
	e.label.set(strings.TrimSpace(label))
	a.focus = &e.binding
}

// padBindingChanged stores the binding's fields as the selected
// control's (or wheel item's) binding: none without actions.
func (a *app) padBindingChanged(e *padEditor) {
	e.changed = true
	t := strings.TrimSpace(e.binding.text)
	if label := strings.TrimSpace(e.label.text); t != "" && label != "" {
		t += " " + label
	}
	p := e.cur()
	if e.sel == "wheel" {
		if e.wheelSel < len(p.Wheel) {
			p.Wheel[e.wheelSel] = t
		}
		return
	}
	if t == "" {
		delete(p.Controls, e.sel)
	} else {
		p.Controls[e.sel] = t
	}
}

// addAction adds an action to the selected binding.
func (a *app) addAction(e *padEditor, action string) {
	keys := strings.TrimSpace(e.binding.text)
	switch {
	case keys == "":
		keys = action
	case len(strings.Split(keys, "+")) >= 4:
		return // at most four actions: the binding error says so
	default:
		keys += "+" + action
	}
	e.binding.set(keys)
	a.padBindingChanged(e)
}

// actionMenu is the Add action menu.
func (a *app) actionMenu(e *padEditor) []menuItem {
	var items []menuItem
	pick := func(act string) menuItem {
		return menuItem{label: act, fn: func() { a.addAction(e, act) }}
	}
	for _, g := range actionGroups {
		var sub []menuItem
		if len(g.sub) == 1 && g.sub[0].name == "" {
			for _, act := range g.sub[0].actions {
				sub = append(sub, pick(act))
			}
		} else {
			for _, s := range g.sub {
				var acts []menuItem
				for _, act := range s.actions {
					acts = append(acts, pick(act))
				}
				sub = append(sub, menuItem{label: s.name, sub: acts})
			}
		}
		items = append(items, menuItem{label: g.name, sub: sub})
	}
	return items
}

// padErrors are the mapping's problems, by port, or nil.
func (e *padEditor) padErrors() []string {
	var out []string
	for i, p := range e.pads {
		for _, err := range p.Validate() {
			out = append(out, "Port "+itoa(i+1)+": "+err.Error())
		}
	}
	return out
}

func (a *app) padKey(sc int32, ctrl bool) {
	if e := a.padEd; e.preview {
		if sc == scEscape || sc == scReturn || sc == scKPEnter {
			e.preview = false
		}
		return
	}
	if e := a.padEd; e.capture {
		// Any key, Esc too (a DOS key like any other): it's added.
		if name := scancodeActions[sc]; name != "" {
			a.addAction(e, name)
		}
		// Focus comes back at the next draw, once the key's text input
		// event (right behind this one) has gone nowhere.
		e.capture, e.refocus = false, true
		return
	}
	if e := a.padEd; sc == scTab && (a.focus == &e.binding || a.focus == &e.label) {
		if a.focus == &e.binding {
			a.focus = &e.label
		} else {
			a.focus = &e.binding
		}
		return
	}
	if a.focus != nil && sc != scEscape && a.focus.key(sc, ctrl) {
		return
	}
	if sc == scEscape {
		a.padEd, a.focus = nil, nil
	}
}

// savePadEditor writes the mapping into the manifest and repacks.
func (a *app) savePadEditor() {
	e := a.padEd
	keeps := func() bool {
		m := *e.m
		m.Input = manifest.Input{}
		for _, p := range e.pads {
			if len(p.Controls) > 0 || len(p.Wheel) > 0 {
				m.Input.Pad = append(m.Input.Pad, manifest.PadFrom(p))
			}
		}
		return sameSizes(e.path, &m, func(existing []byte) []byte { return build.BuildDOSYML(&m, existing) })
	}
	if a.staleDSave(e.path, e.name, keeps, a.savePadEditor) {
		return
	}
	pads := e.pads
	// Trailing unmapped ports say nothing.
	for len(pads) > 0 && len(pads[len(pads)-1].Controls) == 0 && len(pads[len(pads)-1].Wheel) == 0 {
		pads = pads[:len(pads)-1]
	}
	var in manifest.Input
	for _, p := range pads {
		var wheel []string
		for _, w := range p.Wheel {
			if strings.TrimSpace(w) != "" {
				wheel = append(wheel, w)
			}
		}
		p.Wheel = wheel
		in.Pad = append(in.Pad, manifest.PadFrom(p))
	}
	m := *e.m
	m.Input = in
	data, err := toml.Marshal(&m)
	if err == nil {
		_, err = manifest.Parse(data, e.name)
	}
	if err != nil {
		a.alert("Can't save the mapping", strings.Split(err.Error(), "\n")...)
		return
	}
	tmp, err := os.CreateTemp("", "doszer-manifest-*.toml")
	if err != nil {
		a.alert("Can't save the mapping", err.Error())
		return
	}
	tmp.Write(data)
	tmp.Close()
	path, name := e.path, e.name
	a.padEd, a.focus = nil, nil
	a.runBackground("Saving "+name, path, "Saved "+name, []string{"repack", "--manifest", tmp.Name(), path, path}, func(err error) {
		os.Remove(tmp.Name())
		if err == nil {
			a.rescan()
		}
	})
}

func (a *app) drawPadEditor() {
	e := a.padEd
	if e == nil {
		return
	}
	if e.refocus {
		a.focus, e.refocus = &e.binding, false
	}
	a.layer = layerModal
	defer func() { a.layer = layerPage }()
	a.fill(0, 0, a.w, a.h, rgba{0, 0, 0, 170})
	a.onClick(0, 0, a.w, a.h, func(bool) {})
	w, h := min(a.w-a.px(40), a.px(1180)), a.h-a.px(40)
	x, y := (a.w-w)/2, (a.h-h)/2
	a.round(x-a.px(1), y-a.px(1), w+a.px(2), h+a.px(2), a.px(14), colLine)
	a.round(x, y, w, h, a.px(14), colPopup)
	p := a.px(18)
	l := &padLayouts[min(a.padLayout, len(padLayouts)-1)]

	// Header: the game, the controller drawn, the ports.
	tx := x + p + a.text(a.ellipsize(e.name, w/3, 17, true), x+p, y+p, 17, true, colText) + a.px(16)
	label := l.name + " ▼"
	lx, ly := tx, y+p-a.px(6)
	names := make([]string, len(padLayouts))
	for i, pl := range padLayouts {
		names[i] = pl.name
	}
	dx := lx + a.button(label, lx, ly, btnNormal, func() {
		a.openPopup(lx, ly, a.px(200), names, a.padLayout, func(i int) { a.padLayout = i })
	}) + a.px(12)
	// The controller shown live: press a button on it to pick that
	// control.
	switch live := a.livePad(e); {
	case live == nil:
		a.text("No controller connected", dx, y+p+a.px(2), 12, false, colFaint)
	case len(a.pads.Pads) == 1:
		a.text(a.ellipsize(live.Name+": press a button to pick it", a.px(320), 12, false), dx, y+p+a.px(2), 12, false, colMuted)
	default:
		var devs []string
		cur := 0
		for i, pd := range a.pads.Pads {
			devs = append(devs, pd.Name)
			if pd == live {
				cur = i
			}
		}
		dl := a.ellipsize(live.Name, a.px(220), 13, false) + " ▼"
		a.button(dl, dx, ly, btnNormal, func() {
			a.openPopup(dx, ly, a.px(280), devs, cur, func(i int) { e.device = a.pads.Pads[i] })
		})
	}
	bx := x + w - p
	if len(e.pads) < padmap.MaxPads {
		bx -= a.buttonW("Add port")
		a.button("Add port", bx, ly, btnNormal, func() {
			e.pads = append(e.pads, padmap.Pad{Controls: map[string]string{}})
			e.port, e.changed = len(e.pads)-1, true
			a.selectPadControl(e, "b")
		})
		bx -= a.px(8)
	}
	if len(e.pads) > 1 {
		bx -= a.buttonW("Remove port")
		a.button("Remove port", bx, ly, btnNormal, func() {
			e.pads = append(e.pads[:e.port], e.pads[e.port+1:]...)
			e.port, e.wheelSel, e.changed = min(e.port, len(e.pads)-1), 0, true
			a.selectPadControl(e, e.sel)
		})
		bx -= a.px(8)
	}
	for i := len(e.pads) - 1; i >= 0; i-- {
		pl := "Port " + itoa(i+1)
		bx -= a.buttonW(pl)
		style := btnNormal
		if i == e.port {
			style = btnOn
		}
		port := i
		a.button(pl, bx, ly, style, func() {
			e.port, e.wheelSel = port, 0
			a.selectPadControl(e, e.sel)
		})
		bx -= a.px(4)
	}

	top := y + p + a.px(42)
	bottom := y + h - p - a.px(46)
	side := a.px(250)
	gap := a.px(14)
	cx, cw := x+p+side+gap, w-2*p-2*side-2*gap

	a.drawPadPanel(e, l, padGroups[0], x+p, top, side, bottom-top)
	a.drawPadPanel(e, l, padGroups[1], x+w-p-side, top, side, bottom-top)

	// Centre: the controller, the binding being edited, the wheel.
	// The controller takes what the binding editor and two rows of
	// wheel items leave.
	editH := a.px(124)
	wheelH := a.px(118)
	drawH := max(a.px(160), bottom-top-editH-wheelH-2*gap)
	a.drawController(e, l, cx, top, cw, drawH)
	ey := top + drawH + gap
	a.drawBindingEditor(e, l, cx, ey, cw, editH)
	wy := ey + editH + gap
	a.drawWheelList(e, cx, wy, cw, bottom-wy)

	// Footer: import, the save's mapping, problems, Cancel and Save.
	by := y + h - p - a.px(32)
	fx := x + p
	fx += a.button("Import…", fx, by, btnNormal, func() {
		for _, path := range pickFiles("Import a gamepad mapping", filePad) {
			a.padImport(path)
		}
	}) + a.px(8)
	if e.savedFrom != "" {
		fx += a.button("From save", fx, by, btnNormal, func() {
			a.confirm("Take the mapping from the save?", "Take it", func() {
				e.pads = append([]padmap.Pad(nil), e.saved...)
				if len(e.pads) == 0 {
					e.pads = []padmap.Pad{{Controls: map[string]string{}}}
				}
				e.port, e.wheelSel, e.changed = 0, 0, true
				a.selectPadControl(e, "b")
			}, "The mapping made in DOSBox Pure's Controller Mapper replaces this one:", e.savedFrom)
		}) + a.px(8)
	}
	errs := e.padErrors()
	note, nc := "", colError
	if len(errs) > 0 {
		note = errs[0]
	} else if ws := padmap.Warnings(e.pads); len(ws) > 0 {
		note, nc = "P"+strings.TrimPrefix(ws[0], "p"), colMuted // lint's pad check
		if len(ws) > 1 {
			note += " (+" + itoa(len(ws)-1) + ")"
		}
	}
	if note != "" {
		a.text(a.ellipsize(note, x+w-p-a.px(200)-fx-a.px(8), 12, false), fx+a.px(8), by+a.px(8), 12, false, nc)
	}
	sx := x + w - p - a.buttonW("Save")
	var save func()
	if e.changed && len(errs) == 0 {
		save = a.savePadEditor
	}
	a.button("Save", sx, by, btnAccent, save)
	sx -= a.buttonW("Cancel") + a.px(8)
	a.button("Cancel", sx, by, btnNormal, func() { a.padEd, a.focus = nil, nil })
	if e.preview {
		a.drawWheelPreview(e)
	}
}

// drawWheelPreview draws the port's action wheel as DOSBox Pure lays it
// out: its items round a circle, the first at the top, clockwise; past
// a dozen, in more rings. A click or Esc closes it.
func (a *app) drawWheelPreview(e *padEditor) {
	items := e.cur().Wheel
	a.fill(0, 0, a.w, a.h, rgba{0, 0, 0, 200})
	a.onClick(0, 0, a.w, a.h, func(bool) { e.preview = false })
	cx, cy := a.w/2, a.h/2
	outer := float64(min(a.w, a.h)) * 0.38
	const perRing = 12
	rings := max(1, (len(items)+perRing-1)/perRing)
	// The wheel's face, and its centre.
	r := int32(outer) + a.px(30)
	a.round(cx-r, cy-r, 2*r, 2*r, r, rgba{40, 40, 46, 255})
	cr := a.px(54)
	a.round(cx-cr, cy-cr, 2*cr, 2*cr, cr, rgba{30, 30, 34, 255})
	title := "Port " + itoa(e.port+1)
	a.text(title, cx-a.textWidth(title, 13, true)/2, cy-a.lineHeight(13, true)/2, 13, true, colMuted)
	n := len(items)
	for ring := 0; ring < rings; ring++ {
		first := ring * perRing
		count := min(perRing, n-first)
		// Inner rings first: the last ring is the outer one.
		rad := outer
		if rings > 1 {
			rad = outer * (0.45 + 0.55*float64(ring)/float64(rings-1))
		}
		for k := 0; k < count; k++ {
			ang := -math.Pi/2 + 2*math.Pi*float64(k)/float64(count)
			ix := cx + int32(rad*math.Cos(ang))
			iy := cy + int32(rad*math.Sin(ang))
			label := bindingShown(items[first+k])
			if strings.TrimSpace(label) == "" {
				label = "(empty)"
			}
			label = a.ellipsize(label, a.px(150), 12, false)
			bw := a.textWidth(label, 12, false) + a.px(20)
			bh := a.lineHeight(12, false) + a.px(12)
			bg := colCard
			if e.sel == "wheel" && e.wheelSel == first+k {
				bg = colAccentDark
			}
			a.round(ix-bw/2, iy-bh/2, bw, bh, bh/2, bg)
			a.text(label, ix-bw/2+a.px(10), iy-bh/2+a.px(6), 12, false, colText)
		}
	}
}

// drawPadPanel draws a side's groups of controls, each a row with its
// binding; a click edits it.
func (a *app) drawPadPanel(e *padEditor, l *padLayout, groups []struct {
	title string
	keys  []string
}, x, y, w, h int32) {
	a.round(x, y, w, h, a.px(10), colCard)
	a.pushClip(x, y, w, h)
	defer a.popClip()
	rh := a.px(28)
	nameW := a.px(76)
	yy := y + a.px(10)
	for _, g := range groups {
		a.text(g.title, x+a.px(14), yy+a.px(4), 12, true, colMuted)
		yy += a.px(24)
		for _, k := range g.keys {
			sel := e.sel == k
			rx, rw := x+a.px(6), w-a.px(12)
			if live := a.livePad(e); live != nil && live.Pressed(k) {
				a.round(rx, yy, rw, rh, a.px(6), rgba{44, 84, 52, 255})
			} else if sel {
				a.round(rx, yy, rw, rh, a.px(6), colCardSel)
			} else if a.hovered(rx, yy, rw, rh) {
				a.round(rx, yy, rw, rh, a.px(6), colCardHover)
			}
			a.text(padRowName(l, k), x+a.px(14), yy+(rh-a.lineHeight(13, false))/2, 13, false, colText)
			bx, bw := x+a.px(14)+nameW, w-a.px(28)-nameW
			binding := e.cur().Controls[k]
			box := colField
			if binding != "" {
				box = rgba{40, 64, 104, 255}
			}
			a.round(bx, yy+a.px(3), bw, rh-a.px(6), a.px(5), box)
			shown, c := "—", colFaint
			if binding != "" {
				shown, c = bindingShown(binding), colText
			}
			sw := a.textWidth(a.ellipsize(shown, bw-a.px(12), 12, false), 12, false)
			a.text(a.ellipsize(shown, bw-a.px(12), 12, false), bx+(bw-sw)/2, yy+(rh-a.lineHeight(12, false))/2, 12, false, c)
			key := k
			a.clipHit(rx, yy, rw, rh, func(bool) { a.selectPadControl(e, key) })
			yy += rh + a.px(2)
		}
		yy += a.px(8)
	}
}

// bindingShown is what a binding shows: its label, else its actions
// (actionShown), e.g. "Left Shift+F1".
func bindingShown(binding string) string {
	if b, err := padmap.ParseBinding(binding); err == nil && b.Label != "" {
		return b.Label
	}
	keys, _, _ := strings.Cut(strings.TrimSpace(binding), " ")
	if keys == "" {
		return ""
	}
	parts := strings.Split(keys, "+")
	for i, k := range parts {
		parts[i] = actionShown(k)
	}
	return strings.Join(parts, "+")
}

// drawController draws the controller and its controls, in a box of the
// controller's proportions inside x, y, w, h.
func (a *app) drawController(e *padEditor, l *padLayout, x, y, w, h int32) {
	bw, bh := w, int32(float64(w)*l.aspect)
	if bh > h {
		bh, bw = h, int32(float64(h)/l.aspect)
	}
	bx, by := x+(w-bw)/2, y+(h-bh)/2
	frac := func(fx, fy float64) (int32, int32) {
		return bx + int32(fx*float64(bw)), by + int32(fy*float64(bh))
	}
	s := min(max(a.px(18), int32(0.062*float64(bw))), a.px(30))
	live := a.livePad(e)
	if t := a.padArtTexture(l, bw, bh, s); t != nil {
		t.used = a.frame
		dst := sdl.Rect{X: bx, Y: by, W: bw, H: bh}
		sdl.RenderCopy(a.ren, t.t, nil, unsafe.Pointer(&dst))
	}
	for key, c := range l.pos {
		g := l.glyphs[key]
		w := s
		round := !strings.ContainsAny(key, "_") && len(g) == 1 || key == "l3" || key == "r3" || strings.Contains(key, "stick")
		if !round {
			w = max(s, a.textWidth(g, 11, true)+a.px(14))
		}
		cx, cy := frac(c[0], c[1])
		// The stick caps follow the sticks, as far as the direction
		// buttons around them.
		if live != nil && (key == "l3" || key == "r3") {
			sx, sy := live.Stick(key == "l3")
			reach := float64(bw) * 0.05
			cx += int32(sx * reach)
			cy += int32(sy * reach)
		}
		px, py := cx-w/2, cy-s/2
		binding := e.cur().Controls[key]
		// Unbound: dark with a ring, so it reads as a button on the body;
		// bound: the accent; held on the controller: lit.
		bg, ring, tc := rgba{26, 26, 30, 255}, rgba{88, 88, 96, 255}, colMuted
		if c, ok := faceColours[g]; ok && l.name == "Xbox" {
			tc = c
		}
		if binding != "" {
			bg, ring, tc = colAccentDark, colAccent, colText
		}
		if live != nil && live.Pressed(key) {
			bg, ring, tc = rgba{60, 130, 70, 255}, colDOS, colText
		}
		if a.hovered(px, py, w, s) {
			ring, tc = colText, colText
			if binding != "" {
				bg = colAccent
			}
		}
		r := a.px(5)
		if round {
			r = s / 2
		}
		if e.sel == key {
			a.round(px-a.px(4), py-a.px(4), w+a.px(8), s+a.px(8), r+a.px(4), colText)
		}
		a.outline(px, py, w, s, r, a.px(1.5), ring, bg)
		// The triggers fill as they're pulled.
		if live != nil && (key == "l2" || key == "r2") {
			if v := live.Trigger(key == "l2"); v > 0.02 {
				fh := int32(v * float64(s-a.px(4)))
				a.round(px+a.px(2), py+s-a.px(2)-fh, w-a.px(4), fh, a.px(3), rgba{60, 130, 70, 200})
			}
		}
		gw := a.textWidth(g, 11, true)
		a.text(g, px+(w-gw)/2, py+(s-a.lineHeight(11, true))/2, 11, true, tc)
		k := key
		a.onClick(px, py, w, s, func(bool) { a.selectPadControl(e, k) })
	}
}

// drawBindingEditor draws the selected control's (or wheel item's)
// binding: its text, Add action, Clear, and what it shows or what's
// wrong with it.
func (a *app) drawBindingEditor(e *padEditor, l *padLayout, x, y, w, h int32) {
	a.round(x, y, w, h, a.px(10), colCard)
	ix, iw := x+a.px(14), w-a.px(28)
	title := "Wheel item " + itoa(e.wheelSel+1)
	if e.sel != "wheel" {
		title = padTitle(l, e.sel)
	}
	a.text(a.ellipsize(title, iw, 14, true), ix, y+a.px(12), 14, true, colText)
	fy := y + a.px(42)
	addW, clrW, keyW := a.buttonW("Add action ▼"), a.buttonW("Clear"), a.buttonW("Press key")
	a.drawField(&e.binding, ix, fy, iw-addW-clrW-keyW-a.px(24))
	kx := ix + iw - addW - clrW - keyW - a.px(16)
	style := btnNormal
	if e.capture {
		style = btnOn
	}
	a.button("Press key", kx, fy, style, func() {
		e.capture = !e.capture
		if e.capture {
			a.focus = nil // the key's typed text mustn't land in the field
		} else {
			a.focus = &e.binding
		}
	})
	axx := ix + iw - addW - clrW - a.px(8)
	a.button("Add action ▼", axx, fy, btnNormal, func() {
		a.openMenuItems(axx, fy+a.px(36), a.actionMenu(e))
	})
	a.button("Clear", ix+iw-clrW, fy, btnNormal, func() {
		e.binding.set("")
		e.label.set("")
		a.padBindingChanged(e)
	})
	ly := fy + a.px(40)
	lw := a.textWidth("Label", 13, false)
	a.text("Label", ix, ly+(a.px(32)-a.lineHeight(13, false))/2, 13, false, colMuted)
	a.drawField(&e.label, ix+lw+a.px(12), ly, iw-addW-clrW-keyW-a.px(24)-lw-a.px(12))
	msg := ""
	t := strings.TrimSpace(e.binding.text)
	if label := strings.TrimSpace(e.label.text); label != "" {
		t += " " + label
	}
	switch {
	case strings.TrimSpace(e.binding.text) == "" && strings.TrimSpace(e.label.text) != "":
		msg = "needs an action"
	case strings.TrimSpace(e.binding.text) != "":
		if _, err := padmap.ParseBinding(t); err != nil {
			msg = err.Error()
		}
	}
	if msg != "" {
		a.text(a.ellipsize(msg, addW+clrW+keyW+a.px(4), 12, false), kx, ly+(a.px(32)-a.lineHeight(12, false))/2, 12, false, colError)
	}
}

// drawWheelList draws the action wheel's items, Add and Remove.
func (a *app) drawWheelList(e *padEditor, x, y, w, h int32) {
	a.round(x, y, w, h, a.px(10), colCard)
	pd := e.cur()
	hx := x + a.px(14)
	a.text("Action wheel", hx, y+a.px(12), 14, true, colText)
	bx := x + w - a.px(14)
	if e.sel == "wheel" && e.wheelSel < len(pd.Wheel) {
		bx -= a.buttonW("Remove")
		a.button("Remove", bx, y+a.px(6), btnNormal, func() {
			pd.Wheel = append(pd.Wheel[:e.wheelSel], pd.Wheel[e.wheelSel+1:]...)
			e.wheelSel, e.changed = max(0, e.wheelSel-1), true
			if len(pd.Wheel) == 0 {
				a.selectPadControl(e, "b")
			} else {
				a.selectPadControl(e, "wheel")
			}
		})
		bx -= a.px(6)
	}
	if len(pd.Wheel) > 0 {
		bx -= a.buttonW("Preview")
		a.button("Preview", bx, y+a.px(6), btnNormal, func() { e.preview = true })
		bx -= a.px(6)
	}
	if len(pd.Wheel) < padmap.MaxWheel {
		bx -= a.buttonW("Add item")
		a.button("Add item", bx, y+a.px(6), btnNormal, func() {
			pd.Wheel = append(pd.Wheel, "")
			e.wheelSel, e.changed = len(pd.Wheel)-1, true
			a.selectPadControl(e, "wheel")
		})
	}
	a.pushClip(x, y+a.px(44), w, h-a.px(48))
	defer a.popClip()
	ly := y + a.px(46)
	if len(pd.Wheel) == 0 {
		a.text("No items: the wheel action opens a menu of these", hx, ly+a.px(4), 12, false, colFaint)
		return
	}
	// Items in two columns, scrolled a row at a time; a newly selected
	// item is brought into view.
	colW := (w - a.px(28) - a.px(14)) / 2
	rh := a.px(28)
	rows := (len(pd.Wheel) + 1) / 2
	visible := max(1, int((h-a.px(48))/(rh+a.px(4))))
	if e.sel == "wheel" && e.wheelSel != e.wheelSeen {
		e.wheelSeen = e.wheelSel
		if r := e.wheelSel / 2; r < e.wheelTop {
			e.wheelTop = r
		} else if r >= e.wheelTop+visible {
			e.wheelTop = r - visible + 1
		}
	}
	e.wheelTop = max(0, min(e.wheelTop, rows-visible))
	e.wheelRect = [4]int32{x, y + a.px(44), w, h - a.px(48)}
	a.scrollbar(x+w-a.px(10), ly, h-a.px(52), e.wheelTop, visible, rows)
	for i, item := range pd.Wheel {
		if i/2 < e.wheelTop || i/2 >= e.wheelTop+visible {
			continue
		}
		cx := hx + int32(i%2)*(colW+a.px(8))
		cy := ly + int32(i/2-e.wheelTop)*(rh+a.px(4))
		sel := e.sel == "wheel" && e.wheelSel == i
		bg := colField
		switch {
		case sel:
			bg = colCardSel
		case a.hovered(cx, cy, colW, rh):
			bg = colCardHover
		}
		a.round(cx, cy, colW, rh, a.px(6), bg)
		shown := bindingShown(item)
		if strings.TrimSpace(shown) == "" {
			shown = "(empty)"
		}
		a.text(a.ellipsize(itoa(i+1)+".  "+shown, colW-a.px(16), 12, false), cx+a.px(10), cy+(rh-a.lineHeight(12, false))/2, 12, false, colText)
		idx := i
		a.clipHit(cx, cy, colW, rh, func(bool) {
			e.wheelSel = idx
			a.selectPadControl(e, "wheel")
		})
	}
}
