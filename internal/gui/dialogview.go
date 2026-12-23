package gui

import (
	"fmt"
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
)

// A dialog is a ui.Dialog (the frame, the buttons, Enter, the stack of
// modals) around a dialogBody (what doszer puts in it).

// Body widths, logical pixels.
const (
	dlgW     = 520 // a message
	dlgRowsW = 680 // a table
	dlgJobW  = 780 // a command's output
	dlgJobH  = 440
)

// openDialog shows d, closing the one shown before it. Without a window
// (a test) d is only recorded.
func (a *app) openDialog(d *dialog) {
	if old := a.dialog; old != nil && old != d {
		a.closeDialog(old)
	}
	a.dialog = d
	if a.ui == nil || d.shown {
		return
	}
	d.app, d.shown = a, true
	b := &dialogBody{a: a, d: d}
	for _, r := range d.rows {
		var l *ui.Link
		if url := r.link; url != "" && canOpen() {
			l = &ui.Link{Text: url, OnClick: func() { a.open(url) }}
		}
		b.links = append(b.links, l)
	}
	d.ud = &ui.Dialog{Title: d.title, Body: b, BodySize: b.size()}
	d.syncButtons()
	d.ud.Open(a.ui)
	a.focusOn(nil) // what had the keyboard under the dialog gives it up
	a.dirty = true
}

// closeDialog closes d if it is shown.
func (a *app) closeDialog(d *dialog) {
	if d == nil {
		return
	}
	if a.dialog == d {
		a.dialog = nil
	}
	if d.shown {
		d.shown = false
		d.ud.Close()
	}
	a.dirty = true
}

// syncButtons makes the ui dialog's buttons d's: the last accent one is
// the Enter button. A button closes the dialog first, so what it opens
// stacks on nothing.
func (d *dialog) syncButtons() {
	if d.ud == nil {
		return
	}
	last := -1
	for i, b := range d.buttons {
		if b.style == btnAccent {
			last = i
		}
	}
	bs := make([]ui.DialogButton, len(d.buttons))
	for i, b := range d.buttons {
		bs[i] = ui.DialogButton{Label: b.label, Keep: b.keep, Default: i == last, Do: func() {
			if !b.keep {
				d.app.closeDialog(d)
			}
			if b.fn != nil {
				b.fn()
			}
		}}
	}
	d.ud.Right = bs
}

// dialogBody is a dialog's content: the lines, an image, an input,
// checks, a table, or a command's output.
type dialogBody struct {
	a     *app
	d     *dialog
	links []*ui.Link // a row's link, or nil
}

func (b *dialogBody) width() int32 {
	switch {
	case b.d.job != nil:
		return dlgJobW
	case len(b.d.rows) > 0:
		return dlgRowsW
	}
	return dlgW
}

// wrapped is the lines wrapped to w pixels. A command line is shortened
// to three.
func (b *dialogBody) wrapped(w int32) []string {
	a, d := b.a, b.d
	var lines []string
	for _, l := range d.lines {
		wl := a.wrapAny(l, w, 13)
		if d.job != nil && !d.job.waiting && len(wl) > 3 {
			wl = append(wl[:2], a.ellipsize(strings.Join(wl[2:], ""), w, 13, false))
		}
		lines = append(lines, wl...)
	}
	return lines
}

// size is the body's size, logical pixels.
func (b *dialogBody) size() ui.Size {
	a, d := b.a, b.d
	w := b.width()
	if d.job != nil {
		return ui.Size{W: w, H: dlgJobH}
	}
	lh := a.lineHeight(13, false) + a.px(4)
	h := int32(len(b.wrapped(a.px(float64(w)))))*lh + a.px(8)
	if d.field != nil {
		h += a.px(44)
	}
	if len(d.checks) > 0 {
		h += int32(len(d.checks))*a.px(36) + a.px(8)
	}
	if d.image != nil {
		h += a.px(float64(d.imageS) + 16)
	}
	if len(d.rows) > 0 {
		h += int32(len(d.rows))*(lh+a.px(6)) + a.px(8)
	}
	s := a.scale
	if s <= 0 {
		s = 1
	}
	return ui.Size{W: w, H: int32(float64(h)/s + 1)}
}

// Draw implements ui.View.
func (b *dialogBody) Draw(c *ui.Canvas, r ui.Rect) {
	a, d := b.a, b.d
	a.cv = c
	d.syncButtons()
	x, w, y := r.X, r.W, r.Y
	lh := a.lineHeight(13, false) + a.px(4)
	if d.image != nil {
		is := a.px(float64(d.imageS))
		ix := x + (w-is)/2
		a.image(d.image, ix, y, is)
		if d.imageMenu != nil {
			c.ContextMenu(ui.Rect{X: ix, Y: y, W: is, H: is}, d.imageMenu)
		}
		y += is + a.px(16)
	}
	for li, l := range b.wrapped(w) {
		col := colMuted
		switch {
		case d.job != nil && d.job.waiting:
			col = colShell // what to do
		case d.job != nil:
			col = colAccent // the command line
		}
		lx := x
		if d.center {
			lx = x + (w-a.textWidth(l, 13, false))/2
		}
		c.SelectableText("lines", li, l, lx, y, 13, false, uiColor(col))
		y += lh
	}
	if d.field != nil {
		c.Field(d.field, x, y+a.px(4), w)
		y += a.px(44)
	}
	if len(d.checks) > 0 {
		y += a.px(8)
		for _, ck := range d.checks {
			on := ck.on
			c.Checkbox(x, y, *on, c.Ellipsize(ck.label, w-a.px(36), 13, false), func() { *on = !*on })
			y += a.px(36)
		}
	}
	if len(d.rows) > 0 {
		b.drawRows(c, x, y+a.px(4), w)
	}
	if d.job != nil {
		b.drawOutput(c, ui.Rect{X: x, Y: y, W: w, H: r.Y + r.H - y})
	}
}

func (b *dialogBody) drawRows(c *ui.Canvas, x, y, w int32) {
	a, d := b.a, b.d
	rowH := a.lineHeight(13, false) + a.px(10)
	c1, c2 := int32(0), int32(0)
	for _, r := range d.rows {
		c1 = max(c1, a.textWidth(r.name, 13, true))
		c2 = max(c2, a.textWidth(r.value, 13, false))
	}
	for i, r := range d.rows {
		c.SelText("rows", sepLine, r.name, x, y, 13, true, uiColor(colText))
		c.SelText("rows", sepColumn, r.value, x+c1+a.px(20), y, 13, false, uiColor(colMuted))
		if r.link != "" {
			lx := x + c1 + c2 + a.px(40)
			if l := b.links[i]; l != nil {
				l.Text = c.Ellipsize(r.link, x+w-lx, 13, false)
				l.Draw(c, lx, y-(c.RowHeight()-a.lineHeight(13, false))/2)
			} else {
				a.text(c.Ellipsize(r.link, x+w-lx, 13, false), lx, y, 13, false, colAccent)
			}
		}
		y += rowH
	}
}

// drawOutput draws a command's output in r, newest at the bottom, and its
// status below. A view scrolled up holds still as more comes.
func (b *dialogBody) drawOutput(c *ui.Canvas, r ui.Rect) {
	a, d := b.a, b.d
	mono := a.lineHeight(12, false) + a.px(3)
	bx, by, bw := r.X, r.Y+a.px(4), r.W
	bh := r.H - a.px(4) - a.px(28)
	if bh < mono {
		return
	}
	a.round(bx, by, bw, bh, a.px(6), colBackground)
	// Long output lines wrap at the box's width, by character.
	cols := max(20, int((bw-a.px(20))/a.monoWidth()))
	var out []string
	for _, l := range d.job.lines() {
		rs := []rune(l)
		for len(rs) > cols {
			out = append(out, string(rs[:cols]))
			rs = rs[cols:]
		}
		out = append(out, string(rs))
	}
	rows := max(1, int((bh-a.px(12))/mono))
	if d.scroll > 0 && len(out) > d.seen && d.seen > 0 {
		d.scroll += len(out) - d.seen
	}
	d.seen = len(out)
	d.scroll = min(d.scroll, max(0, len(out)-rows))
	end := len(out) - d.scroll
	start := max(0, end-rows)
	a.scrollbar(bx+bw-a.px(8), by+a.px(4), bh-a.px(8), start, rows, len(out))
	c.PushClip(ui.Rect{X: bx, Y: by, W: bw, H: bh})
	ly := by + a.px(6)
	for _, l := range out[start:end] {
		col := colText
		if strings.Contains(l, "ERROR:") || strings.HasPrefix(l, "[WARN]") {
			col = colError
		}
		a.monoText(l, bx+a.px(10), ly, col)
		ly += mono
	}
	c.PopClip()

	j := d.job
	status, sc := "Running"+spinner(a.frame), colAccent
	if n := len(j.steps); n > 1 && !j.done {
		status = fmt.Sprintf("Step %d of %d: %s", min(j.cur+1, n), n, status)
	}
	if j.waiting {
		status, sc = "Waiting for you", colShell
	}
	if j.done {
		status, sc = "Done", colDOS
		if j.err != nil {
			status, sc = "Failed: "+j.err.Error(), colError
		}
	}
	a.text(status, bx, r.Y+r.H-a.px(20), 13, false, sc)
}

// Event implements ui.View: Esc closes (not a command still running),
// the arrows and the wheel scroll the output, and a click on the window's
// buttons, which the dialog covers, still works.
func (b *dialogBody) Event(e ui.Event) bool {
	a, d := b.a, b.d
	switch e.Kind {
	case ui.EventKey:
		if e.Key == scEscape {
			if d.job == nil || d.job.done {
				a.closeDialog(d)
			}
			return true
		}
		if d.job == nil {
			return false
		}
		switch e.Key {
		case scUp:
			d.scroll++
		case scDown:
			d.scroll = max(0, d.scroll-1)
		case scPageUp:
			d.scroll += 10
		case scPageDown:
			d.scroll = max(0, d.scroll-10)
		default:
			return false
		}
		return true
	case ui.EventWheel:
		if d.job != nil {
			d.scroll = max(0, d.scroll+int(e.Wheel)*3)
			return true
		}
	case ui.EventMouseDown:
		if e.Button == 1 && a.ui != nil && e.Y < a.title.height.Load() {
			if bx, bw := a.title.buttonsStart.Load(), a.titleButtonW(); e.X >= bx && bw > 0 {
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
		}
	}
	return false
}
