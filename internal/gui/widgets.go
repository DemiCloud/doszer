package gui

import (
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
)

// Layers, drawn in order: a click goes to the topmost. layerPopup is an
// open DemiGlass menu or dropdown: it blocks the layers below.
const (
	layerPage = iota
	layerModal
	layerPopup
	layerWindow // the window's own buttons (titlebar.go): above everything, a dialog open or not
)

// hit is a clickable area drawn this frame.
type hit struct {
	x, y, w, h int32
	layer      int
	fn         func(double bool)
}

// onClick registers fn for a click in the rectangle, on the layer being
// drawn.
func (a *app) onClick(x, y, w, h int32, fn func(double bool)) {
	a.hits = append(a.hits, hit{x, y, w, h, a.layer, fn})
}

// top is the topmost layer open: clicks and hover below it are blocked.
func (a *app) top() int {
	switch {
	case a.menuUp:
		return layerPopup
	case a.modalOpen() || a.dialog != nil || a.exp != nil || a.add != nil || a.settingsOpen || a.edit != nil || a.padEd != nil || a.info != nil:
		return layerModal
	}
	return layerPage
}

// hovered reports whether the mouse is over the rectangle, on a layer
// that can be hovered.
func (a *app) hovered(x, y, w, h int32) bool {
	return a.layer >= a.top() && a.mx >= x && a.mx < x+w && a.my >= y && a.my < y+h && a.inClip(a.mx, a.my)
}

func (a *app) click(double bool) {
	top := a.top()
	for i := len(a.hits) - 1; i >= 0; i-- {
		h := a.hits[i]
		if h.layer < top {
			break
		}
		if a.mx >= h.x && a.mx < h.x+h.w && a.my >= h.y && a.my < h.y+h.h {
			h.fn(double)
			return
		}
	}
	// A click outside every field ends editing.
	if top == layerPage {
		a.blur()
	}
}

// clipRect is a clip rectangle, in pixels.
type clipRect struct{ X, Y, W, H int32 }

// Clipping: rectangles intersect as they nest.
func (a *app) pushClip(x, y, w, h int32) {
	r := clipRect{X: x, Y: y, W: w, H: h}
	if n := len(a.clips); n > 0 {
		c := a.clips[n-1]
		x0, y0 := max(r.X, c.X), max(r.Y, c.Y)
		x1, y1 := min(r.X+r.W, c.X+c.W), min(r.Y+r.H, c.Y+c.H)
		r = clipRect{X: x0, Y: y0, W: max(0, x1-x0), H: max(0, y1-y0)}
	}
	a.clips = append(a.clips, r)
	a.cv.PushClip(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H})
}

func (a *app) popClip() {
	a.clips = a.clips[:len(a.clips)-1]
	a.cv.PopClip()
}

func (a *app) inClip(x, y int32) bool {
	if len(a.clips) == 0 {
		return true
	}
	c := a.clips[len(a.clips)-1]
	return x >= c.X && x < c.X+c.W && y >= c.Y && y < c.Y+c.H
}

// clipHit registers fn for the part of the rectangle inside the clip.
func (a *app) clipHit(x, y, w, h int32, fn func(bool)) {
	if n := len(a.clips); n > 0 {
		c := a.clips[n-1]
		x0, y0 := max(x, c.X), max(y, c.Y)
		x1, y1 := min(x+w, c.X+c.W), min(y+h, c.Y+c.H)
		if x1 <= x0 || y1 <= y0 {
			return
		}
		x, y, w, h = x0, y0, x1-x0, y1-y0
	}
	a.onClick(x, y, w, h, fn)
}

// Button styles.
const (
	btnNormal = iota
	btnOn     // a selected tab or toggle
	btnAccent // the main action
	btnGhost  // no background until hovered
)

// buttonW is a button's width for label.
func (a *app) buttonW(label string) int32 {
	label, arrow := strings.CutSuffix(label, " ▼")
	w := a.textWidth(label, 13, false) + a.px(24)
	if arrow {
		w += a.px(16)
	}
	return w
}

// button draws a button whose label may end in " ▼" (a dropdown), runs fn
// when clicked, and returns its width.
func (a *app) button(label string, x, y int32, style int, fn func()) int32 {
	w, h := a.buttonW(label), a.px(32)
	label, arrow := strings.CutSuffix(label, " ▼")
	col, tc := colButton, colText
	switch style {
	case btnOn:
		col = colButtonOn
	case btnAccent:
		col = colAccentDark
	case btnGhost:
		col = rgba{}
	}
	if fn == nil {
		tc = colFaint
		if style == btnAccent {
			col = colButton
		}
	} else if a.hovered(x, y, w, h) {
		col = colCardSel
		if style == btnAccent {
			col = colAccent
		}
	}
	if col.a != 0 {
		a.round(x, y, w, h, a.px(6), col)
	}
	lh := a.lineHeight(13, false)
	tw := a.text(label, x+a.px(12), y+(h-lh)/2, 13, false, tc)
	if arrow {
		al := a.lineHeight(8, false)
		a.text("▼", x+a.px(18)+tw, y+(h-al)/2, 8, false, colMuted)
	}
	if fn != nil {
		a.clipHit(x, y, w, h, func(bool) { fn() })
	}
	return w
}

// drawField draws f. Only a field on the top layer takes the keyboard
// and clicks; one under a dialog or popup is drawn disabled.
func (a *app) drawField(f *ui.Field, x, y, w int32) {
	if a.layer < a.top() {
		d := f.Disabled
		f.Disabled = true
		a.cv.Field(f, x, y, w)
		f.Disabled = d
		return
	}
	a.cv.Field(f, x, y, w)
}

// drawTextArea draws t in r, like drawField.
func (a *app) drawTextArea(t *ui.TextArea, r ui.Rect) {
	if a.layer < a.top() {
		d := t.Disabled
		t.Disabled = true
		a.cv.TextArea(t, r, false)
		t.Disabled = d
		return
	}
	a.cv.TextArea(t, r, a.cv.Focused(t))
}

// focusOn gives the keyboard to f (a *ui.Field or *ui.TextArea); nil takes it away.
func (a *app) focusOn(f ui.Focusable) {
	if u := uiApp.Load(); u != nil {
		u.Focus(f)
	}
}

// focused is the field that has the keyboard, or nil.
func (a *app) focused() *ui.Field {
	if a.ui == nil {
		return nil
	}
	f, _ := a.ui.Focused().(*ui.Field)
	return f
}

// focusedArea is the text area that has the keyboard, or nil.
func (a *app) focusedArea() *ui.TextArea {
	if a.ui == nil {
		return nil
	}
	t, _ := a.ui.Focused().(*ui.TextArea)
	return t
}

// focusedIs is whether f has the keyboard.
func (a *app) focusedIs(f *ui.Field) bool { return a.cv != nil && a.cv.Focused(f) }

// editing is whether a text field or area has the keyboard.
func (a *app) editing() bool { return a.focused() != nil || a.focusedArea() != nil }

func (a *app) blur() {
	if f := a.focused(); f != nil && f != &a.search {
		a.focusOn(nil)
	}
	if a.page == pageGames {
		a.focusOn(&a.search)
	}
}

// Dropdowns and menus are DemiGlass's: a popup opens from a click or from
// drawing, is drawn over everything, and takes the mouse and keys until
// it closes. doszer only learns that one is open (menuUp, set each frame).

// openPopup opens a dropdown under a button whose top is y.
func (a *app) openPopup(x, y, w int32, items []string, current int, pick func(int)) {
	if a.cv == nil {
		return
	}
	a.cv.OpenPopup(x, y, w, items, current, pick)
	a.menuUp, a.dirty = true, true
}

// openMenu opens a context menu at x, y: items with no current one.
func (a *app) openMenu(x, y int32, items []string, pick func(int)) {
	if a.cv == nil {
		return
	}
	a.cv.OpenMenu(x, y, items, pick)
	a.menuUp, a.dirty = true, true
}

// openMenuItems opens a menu's items at x, y; a submenu opens beside its
// item, the menu staying open.
func (a *app) openMenuItems(x, y int32, items []menuItem) {
	if a.cv == nil {
		return
	}
	a.cv.OpenMenuItems(x, y, uiItems(items))
	a.menuUp, a.dirty = true, true
}

// uiItems are items as DemiGlass's menu items: "-" a separator, a "• "
// label the current choice (a dot), keys a shortcut shown beside it.
func uiItems(items []menuItem) []ui.MenuItem {
	out := make([]ui.MenuItem, len(items))
	for i, it := range items {
		if it.label == "-" {
			out[i] = ui.MenuItem{Separator: true}
			continue
		}
		label, cur := strings.CutPrefix(it.label, "• ")
		// "&" marks a hotkey in DemiGlass's menus: a name's is literal.
		out[i] = ui.MenuItem{Label: strings.ReplaceAll(label, "&", "&&"), Shortcut: it.keys,
			Disabled: it.off, Checked: cur, Radio: cur, Do: it.fn}
		if it.sub != nil {
			out[i].Sub = uiItems(it.sub)
		}
	}
	return out
}

// rightClick selects what's under the mouse, then opens its menu.
func (a *app) rightClick() {
	a.menuAt = nil
	a.rightClicking = true
	a.click(false)
	a.rightClicking = false
	if a.menuAt != nil {
		a.menuAt()
	}
}

// textKey is whether the field or text area that has the keyboard uses
// the key: DemiGlass edits with it, so doszer leaves it alone.
func (a *app) textKey(sc int32, ctrl bool) bool {
	if sc == scEscape {
		return false
	}
	if ctrl && (sc == scA || sc == scC || sc == scX || sc == scV || sc == scZ || sc == scY) {
		return a.editing()
	}
	if f := a.focused(); f != nil && !f.Disabled {
		switch sc {
		case scBackspace, scDelete:
			return !f.ReadOnly
		case scLeft, scRight, scHome, scEnd:
			return !f.Nav
		case scReturn, scKPEnter:
			return f.OnEnter != nil && !f.ReadOnly
		}
		return false
	}
	if t := a.focusedArea(); t != nil && !t.Disabled {
		switch sc {
		case scBackspace, scDelete, scLeft, scRight, scUp, scDown, scHome, scEnd, scPageUp, scPageDown, scReturn, scKPEnter, scTab:
			return true
		}
	}
	return false
}

// SDL scancodes.
const (
	scY         = 28
	scZ         = 29
	scA         = 4
	scG         = 10
	scC         = 6
	scS         = 22
	scN         = 17
	scQ         = 20
	scO         = 18
	scB         = 5
	scL         = 15
	scR         = 21
	scV         = 25
	scX         = 27
	sc1         = 30
	sc2         = 31
	sc3         = 32
	sc4         = 33
	scReturn    = 40
	scEscape    = 41
	scBackspace = 42
	scTab       = 43
	scComma     = 54
	scF5        = 62
	scHome      = 74
	scPageUp    = 75
	scDelete    = 76
	scEnd       = 77
	scPageDown  = 78
	scRight     = 79
	scLeft      = 80
	scDown      = 81
	scUp        = 82
	scKPEnter   = 88
)

// Selectable text is DemiGlass's (ui.Canvas.SelectableText): lines of a
// region are numbered from 0 as they are drawn, every line every frame.
// These number them, to keep the call sites short.

// selNext is the next line number of region id this frame.
func (a *app) selNext(id string) int {
	n := a.selN[id]
	a.selN[id] = n + 1
	return n
}

// selOn reports whether text drawn now can take the mouse: not on a layer
// below an open dialog of ours, which DemiGlass doesn't know of.
func (a *app) selOn() bool { return a.cv != nil && a.layer >= a.top() }

// stext draws s like text and makes it selectable, as the next line of
// region id.
func (a *app) stext(id, s string, x, y int32, size float64, bold bool, c rgba) int32 {
	n := a.selNext(id)
	if !a.selOn() {
		a.selFull(id, n, s)
		return a.text(s, x, y, size, bold, c)
	}
	return a.cv.SelectableText(id, n, s, x, y, size, bold, uiColor(c))
}

// smono is stext in the monospaced face, 12 logical pixels.
func (a *app) smono(id, s string, x, y int32, c rgba) int32 {
	n := a.selNext(id)
	if !a.selOn() {
		a.selFull(id, n, s)
		return a.monoText(s, x, y, c)
	}
	return a.cv.SelectableMono(id, n, s, x, y, uiColor(c))
}

// selHidden adds s as the next line of region id without drawing it (a
// line scrolled out of view).
func (a *app) selHidden(id, s string) { a.selFull(id, a.selNext(id), s) }

// selFull makes line n of region id copy as s, whatever was drawn (an
// ellipsized name).
func (a *app) selFull(id string, n int, s string) {
	if a.cv != nil {
		a.cv.SelectableLine(id, n, s)
	}
}

// copyText puts text on the clipboard.
func (a *app) copyText(text string) {
	if text == "" {
		return
	}
	setClip(text)
	a.say("Copied", false)
}

// checkbox draws a checkbox at x, y (a row's control: the row's label says
// what it is), with label beside it if given, both toggling it; returns
// its width. A nil fn greys it.
func (a *app) checkbox(x, y int32, on bool, label string, fn func()) int32 {
	s := a.px(20)
	by := y + (a.px(32)-s)/2
	w := s
	if label != "" {
		w += a.px(10) + a.textWidth(label, 13, false)
	}
	hover := fn != nil && a.hovered(x, y, w, a.px(32))
	border, fill := colLine, colField
	switch {
	case fn == nil:
		border = rgba{55, 55, 60, 255}
	case on:
		border, fill = colAccent, colAccent
		if hover {
			border, fill = colText, colAccent
		}
	case hover:
		border = colMuted
	}
	a.outline(x, by, s, s, a.px(5), a.px(1.5), border, fill)
	if on {
		c := colText
		if fn == nil {
			c = colFaint
		}
		a.imageTint(a.checkMark(), x, by, s, uiColor(c))
	}
	if label != "" {
		c := colText
		if fn == nil {
			c = colFaint
		}
		lh := a.lineHeight(13, false)
		a.text(label, x+s+a.px(10), y+(a.px(32)-lh)/2, 13, false, c)
	}
	if fn != nil {
		a.clipHit(x, y, w, a.px(32), func(bool) { fn() })
	}
	return w
}
