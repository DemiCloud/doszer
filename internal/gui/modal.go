package gui

import "github.com/DemiCloud/DemiGlass/ui"

// A pageModal is one of doszer's own pages (first-run setup, Create
// child...) as a ui.Dialog: DemiGlass draws the frame and the buttons,
// blocks the page below, and gives Tab, Enter and Esc; doszer draws the
// body. The body draws with the canvas it is given (c.Button, c.Field,
// c.Checkbox, c.Hovered): doszer's own widgets take their clicks from
// the page, which a modal shuts out.
type pageModal struct {
	title   string
	size    ui.Size                       // the body, logical pixels
	draw    func(c *ui.Canvas, r ui.Rect) // r is the body, physical pixels
	event   func(e ui.Event) bool         // before Enter and Esc; may be nil
	buttons []ui.DialogButton             // at the right; Default is Enter's, Cancel is Esc's
	onClose func()                        // once, however it closed: clears the page's state

	ud   *ui.Dialog
	done bool
}

// openModal shows m. Without a window (a test) m is only recorded.
func (a *app) openModal(m *pageModal) {
	if a.ui == nil {
		return
	}
	m.ud = &ui.Dialog{Title: m.title, Body: &modalBody{a: a, m: m}, BodySize: m.size, Right: m.buttons, OnClose: func() {
		if !m.done {
			m.done = true
			m.onClose()
		}
	}}
	m.ud.Open(a.ui)
	a.focusOn(nil) // what had the keyboard under the modal gives it up
	a.dirty = true
}

// close closes m and clears the page's state, a window or not.
func (m *pageModal) close() {
	if m == nil || m.done {
		return
	}
	m.done = true
	if m.onClose != nil {
		m.onClose()
	}
	if m.ud != nil {
		m.ud.Close()
	}
}

// modalBody is a pageModal's content, a ui.View.
type modalBody struct {
	a *app
	m *pageModal
}

// Draw implements ui.View.
func (b *modalBody) Draw(c *ui.Canvas, r ui.Rect) {
	b.a.cv = c
	b.a.inModal = true // its text may be selected
	defer func() { b.a.inModal = false }()
	b.m.draw(c, r)
}

// Event implements ui.View: the page's keys, then a click on the window's
// buttons, which the modal covers, still works.
func (b *modalBody) Event(e ui.Event) bool {
	if b.m.event != nil && b.m.event(e) {
		return true
	}
	return b.a.windowButtons(e)
}

// windowButtons handles a click on the title bar's minimize, maximize and
// close buttons, which a modal covers.
func (a *app) windowButtons(e ui.Event) bool {
	if e.Kind != ui.EventMouseDown || e.Button != 1 || a.ui == nil || e.Y >= a.title.height.Load() {
		return false
	}
	bx, bw := a.title.buttonsStart.Load(), a.titleButtonW()
	if e.X < bx || bw <= 0 {
		return false
	}
	switch (e.X - bx) / bw {
	case 0:
		a.ui.Minimize()
	case 1:
		if a.ui.Maximized() {
			a.ui.Restore()
		} else {
			a.ui.Maximize()
		}
	case 2:
		a.quit = true
	}
	return true
}

// modalOpen reports whether a ui modal (a dialog or a pageModal) is open.
func (a *app) modalOpen() bool { return a.ui != nil && a.ui.ModalOpen() }
