package gui

import (
	"runtime"
	"sync/atomic"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/DemiCloud/doszer/internal/gamepad"
	"github.com/DemiCloud/doszer/internal/sdl"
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

// heldMods is the modifier state of the last event.
var heldMods uint16

func modsOf(e ui.Event) uint16 {
	var m uint16
	if e.Ctrl {
		m |= sdl.KmodCtrl
	}
	if e.Shift {
		m |= sdl.KmodShift
	}
	if e.Alt {
		m |= sdl.KmodAlt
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
	// DemiGlass blocks hover on the page while a menu is open: a rectangle
	// that holds the pointer is not hovered then.
	a.menuUp = !c.Hovered(ui.Rect{X: -1 << 20, Y: -1 << 20, W: 1 << 21, H: 1 << 21})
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
		a.selDrag()
		a.dragSel()
	case ui.EventMouseUp:
		a.tsel.drag = false
		a.endDrags()
	case ui.EventWheel:
		a.wheel(e.Wheel)
	case ui.EventMouseDown:
		a.mx, a.my = e.X, e.Y
		a.mouseDown(e.Button, int(e.Clicks))
	}
	return true
}

// padEvent handles a controller event forwarded from the SDL thread.
func (a *app) padEvent(e *sdl.Event) {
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

// startPads runs SDL's event loop for controllers only, on its own thread,
// and forwards the events to the UI thread.
func startPads() (pads *gamepad.Set, stop func()) {
	ch := make(chan *gamepad.Set, 1)
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if sdl.Init(sdl.InitEvents) != 0 {
			ch <- &gamepad.Set{}
			return
		}
		defer sdl.Quit()
		set := gamepad.Open()
		if set == nil {
			set = &gamepad.Set{}
		}
		defer set.Close()
		ch <- set
		var e sdl.Event
		for {
			select {
			case <-done:
				return
			default:
			}
			if sdl.WaitEventTimeout(&e, 100) == 0 {
				continue
			}
			for {
				ev := e
				if u, a := uiApp.Load(), padApp.Load(); u != nil && a != nil {
					u.Post(func() {
						if a := padApp.Load(); a != nil {
							a.padEvent(&ev)
						}
					})
				}
				if sdl.PollEvent(&e) == 0 {
					break
				}
			}
		}
	}()
	pads = <-ch
	return pads, func() {
		close(done)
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
