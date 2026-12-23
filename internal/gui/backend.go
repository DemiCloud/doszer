package gui

import (
	"sync/atomic"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/DemiCloud/doszer/internal/gamepad"
)

// uiApp is the running DemiGlass app; nil before the window exists.
var uiApp atomic.Pointer[ui.App]

func clipText() string {
	if u := uiApp.Load(); u != nil {
		return u.Clipboard()
	}
	return ""
}

func setClip(s string) {
	if u := uiApp.Load(); u != nil {
		u.SetClipboard(s)
	}
}

// Modifier bits of a key event, as the selection and shortcuts test them.
const (
	modShift uint16 = 1 << iota
	modCtrl
	modAlt
)

// heldMods is the modifier state of the last event.
var heldMods uint16

func modsOf(e ui.Event) uint16 {
	var m uint16
	if e.Ctrl {
		m |= modCtrl
	}
	if e.Shift {
		m |= modShift
	}
	if e.Alt {
		m |= modAlt
	}
	return m
}

// root is the window's single view.
type root struct{ a *app }

func (r *root) Draw(c *ui.Canvas, rc ui.Rect) {
	a := r.a
	a.cv = c
	a.w, a.h = rc.W, rc.H
	s := float64(c.Px(1000)) / 1000
	if s != a.scale {
		a.scale = s
		a.clearCaches()
	}
	a.clips = a.clips[:0]
	a.menuUp = a.ui != nil && a.ui.PopupOpen() // a.ui is nil on a simulated window's first frame
	a.render()
}

// Event handles e, reporting whether doszer took it; a key or text for
// the field or text area that has the keyboard is left to DemiGlass.
func (r *root) Event(e ui.Event) bool {
	return r.a.uiEvent(e)
}

func (a *app) uiEvent(e ui.Event) bool {
	a.dirty = true
	heldMods = modsOf(e)
	if a.bar.Event(e) {
		return true
	}
	if a.away && e.Kind != ui.EventFocusLost {
		// Back from another program (a download, a file manager, a
		// game): the folders may have changed.
		a.away = false
		if a.o.Screenshot == "" {
			a.refresh()
		}
	}
	switch e.Kind {
	case ui.EventFocusLost:
		a.away = true
	case ui.EventDropFile:
		for _, p := range e.Files {
			a.drop(p)
		}
		a.ui.Raise()
	case ui.EventText:
		return !a.editing()
	case ui.EventKey:
		return a.key(e.Key, modsOf(e))
	case ui.EventMouseMove:
		a.mx, a.my = e.X, e.Y
		a.dragSel()
	case ui.EventMouseUp:
		a.endDrags()
	case ui.EventWheel:
		a.wheel(e.Wheel)
	case ui.EventMouseDown:
		a.mx, a.my = e.X, e.Y
		a.mouseDown(e.Button, int(e.Clicks))
	}
	return true
}

// padEvent handles a controller event forwarded from the pad reader.
func (a *app) padEvent(e gamepad.Event) {
	a.dirty = true
	a.pads.Event(e)
	if a.padEd != nil && !a.menuUp && a.dialog == nil {
		// A controller's press selects that control in the editor.
		if p, c := a.pads.Control(e); c != "" {
			a.padEd.device = p
			a.selectPadControl(a.padEd, c)
		}
	}
}

var padApp atomic.Pointer[app]

// startPads opens the controllers and forwards their events to the UI
// goroutine until stop.
func startPads() (pads *gamepad.Set, stop func()) {
	set := gamepad.Open()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for ev := range set.Events() {
			if u, a := uiApp.Load(), padApp.Load(); u != nil && a != nil {
				u.Post(func() {
					if a := padApp.Load(); a != nil {
						a.padEvent(ev)
					}
				})
			}
		}
	}()
	return set, func() {
		set.Close()
		<-finished
	}
}

const pollEvery = 100 * time.Millisecond

// poll takes finished background work; it runs every pollEvery.
func (a *app) poll() {
	select {
	case r := <-a.scanCh:
		a.scanned(r)
	case r := <-a.sysCh:
		a.systemsScanned(r)
	case r := <-a.corkCh:
		a.corkChecked(r)
	case r := <-a.runCh:
		a.finished(r)
	case r := <-a.logsCh:
		a.logsRead(r)
	case r := <-a.storeCh:
		a.storageScanned(r)
	case r := <-a.infoCh:
		a.infoRead(r)
	case db := <-a.pureCh:
		a.pureDOSLoaded(db)
	case ds := <-a.driveCh:
		a.drivesRead(ds)
	default:
	}
	a.pollJobs()
	if a.busy() {
		a.dirty = true // the status bar's activity
	}
	if a.message != "" && !a.msgErr && time.Since(a.msgAt) > 6*time.Second {
		a.message, a.dirty = "", true
	}
	if a.quit {
		a.ui.Quit()
	}
}
