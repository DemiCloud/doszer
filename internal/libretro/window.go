package libretro

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"sync"
	"sync/atomic"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/DemiCloud/doszer/internal/runlog"
)

// window is the player's DemiGlass window. The UI runs on its own thread;
// the core thread talks to it through a queue of events going in, a
// snapshot of what to draw going out, and ui.App.Post for window calls.
type window struct {
	app  *ui.App
	done chan struct{} // closed when the window has closed
	err  error         // what App.Run returned, after done

	closeReq atomic.Bool // the user closed the window
	frame    atomic.Pointer[ui.Frame]

	mu         sync.Mutex
	events     []ui.Event
	left       []barField
	right      []barField
	aspect     float64
	fullscreen bool
	view       ui.Rect // where the frame was last drawn, in window pixels
	canCapture bool
	scale      float64
}

// openWindow opens the window, w x h logical pixels of picture plus the
// status bar, and waits for its first frame.
func openWindow(h *host, w, ht int32) (*window, error) {
	win := &window{done: make(chan struct{}), aspect: 4.0 / 3, scale: 1}
	ready := make(chan struct{})
	var once sync.Once
	cfg := ui.Config{
		Title: h.title,
		Size:  ui.Size{W: w, H: ht + barHeight},
		Root:  win,
		Icon:  iconImage(),
		OnShow: func() {
			win.mu.Lock()
			win.canCapture = win.app.CanCapture()
			win.mu.Unlock()
			once.Do(func() { close(ready) })
		},
		OnCloseRequest: func() bool { win.closeReq.Store(true); return false },
	}
	win.app = ui.New(cfg)
	go func() {
		win.err = win.app.Run()
		close(win.done)
	}()
	select {
	case <-ready:
	case <-win.done:
		return nil, errors.Join(errors.New("the window did not open"), win.err)
	}
	return win, nil
}

// close closes the window and waits for it.
func (w *window) close() {
	if f := w.frame.Swap(nil); f != nil {
		w.app.Post(f.Close)
	}
	w.app.Quit()
	<-w.done
}

// Event queues the window's input for the core thread.
func (w *window) Event(e ui.Event) bool {
	switch e.Kind {
	case ui.EventKey, ui.EventKeyUp, ui.EventText, ui.EventWheel, ui.EventMouseDown, ui.EventMouseUp,
		ui.EventMouseMove, ui.EventDropFile, ui.EventFocusLost:
	default:
		return false
	}
	w.mu.Lock()
	if e.Kind == ui.EventMouseMove && len(w.events) > 0 {
		// Moves arrive far faster than frames: fold them into the last.
		if last := &w.events[len(w.events)-1]; last.Kind == ui.EventMouseMove {
			e.DX += last.DX
			e.DY += last.DY
			*last = e
			w.mu.Unlock()
			return true
		}
	}
	w.events = append(w.events, e)
	w.mu.Unlock()
	return true
}

// take returns the queued events.
func (w *window) take() []ui.Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	ev := w.events
	w.events = nil
	return ev
}

// Draw draws the frame at the core's aspect ratio on black, and the status
// bar along the bottom unless fullscreen.
func (w *window) Draw(c *ui.Canvas, r ui.Rect) {
	w.mu.Lock()
	left, right, aspect, full := w.left, w.right, w.aspect, w.fullscreen
	w.mu.Unlock()

	c.Fill(r, ui.RGBA{A: 255})
	bar := int32(0)
	if !full {
		bar = c.Px(barHeight)
	}
	px := func(n float64) int32 { return int32(math.Round(float64(c.Px(1000)) / 1000 * n)) }
	view := fit(r.W, r.H-bar, aspect)
	view.X += r.X
	view.Y += r.Y
	w.mu.Lock()
	w.view = view
	w.scale = float64(c.Px(1000)) / 1000
	w.mu.Unlock()
	if f := w.frame.Load(); f != nil {
		c.Frame(f, view, ui.FrameOpts{Prescale: true})
	}
	if bar == 0 {
		return
	}
	y := r.Y + r.H - bar
	c.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: bar}, rgba(barBackground))
	c.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: max(1, px(0.5))}, rgba(barLine))
	ty := y + (bar-c.LineHeight(barText, false))/2
	x := r.X + px(barPad)
	for i, f := range left {
		if i > 0 {
			x += px(barGap)
			c.Fill(ui.Rect{X: x, Y: y + bar/4, W: max(1, px(1)), H: bar / 2}, rgba(barLine))
			x += px(barGap)
		}
		if f.text != "" {
			c.Text(f.text, x, ty, barText, false, rgba(f.c))
		}
		x += max(c.TextWidth(f.text, barText, false), c.TextWidth(f.widest, barText, false))
	}
	x = r.X + r.W - px(barPad)
	for i := len(right) - 1; i >= 0; i-- {
		f := right[i]
		x -= c.TextWidth(f.text, barText, false)
		c.Text(f.text, x, ty, barText, false, rgba(f.c))
		if i > 0 {
			x -= px(barGap)
			c.Fill(ui.Rect{X: x, Y: y + bar/4, W: max(1, px(1)), H: bar / 2}, rgba(barLine))
			x -= px(barGap)
		}
	}
}

func rgba(c rgb) ui.RGBA { return ui.RGBA{R: c.r, G: c.g, B: c.b, A: 255} }

// iconImage is doszer's icon, nil if it does not decode.
func iconImage() image.Image {
	img, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		return nil
	}
	return img
}

// draw hands the window the current state and asks for a redraw.
func (h *host) draw() {
	w := h.win
	if w == nil {
		return
	}
	left, right := h.fields()
	w.mu.Lock()
	w.left, w.right, w.fullscreen = left, right, h.fullscreen
	if h.texW > 0 {
		w.aspect = aspect(h.av.geometry, h.texH)
	}
	w.mu.Unlock()
	w.app.Invalidate()
}

// setFrame shows pix, a frame of fw x fh pixels (XRGB8888, pitch bytes a
// row), replacing the window's picture when the size changed.
func (h *host) setFrame(pix []byte, fw, fh, pitch int) {
	w := h.win
	if w == nil {
		return
	}
	f := w.frame.Load()
	if cw, ch := 0, 0; f != nil {
		cw, ch = f.Size()
		if cw != fw || ch != fh {
			f = nil
		}
	}
	if f == nil {
		f = ui.NewFrame(fw, fh)
		if old := w.frame.Swap(f); old != nil {
			w.app.Post(old.Close)
		}
	}
	f.Update(pix, pitch, ui.FrameXRGB)
}

// show updates the window's picture with the core's frame, stretched to
// the core's aspect ratio: ui.Frame fits its own pixel proportions, and
// DOS modes like 320x200 are shown 4:3.
func (h *host) show(pix []byte, width, height, pitch int) {
	if h.win == nil {
		return
	}
	a := aspect(h.av.geometry, uint32(height))
	fw, fh := width, height
	if v := int(math.Round(float64(height) * a)); v > width {
		fw = v
	} else if v := int(math.Round(float64(width) / a)); v > height {
		fh = v
	}
	if fw == width && fh == height {
		h.setFrame(pix, fw, fh, pitch)
		return
	}
	if len(h.stretch) != fw*fh*4 {
		h.stretch = make([]byte, fw*fh*4)
	}
	for y := 0; y < fh; y++ {
		src := pix[(y*height/fh)*pitch:]
		dst := h.stretch[y*fw*4 : (y+1)*fw*4]
		for x := 0; x < fw; x++ {
			s := (x * width / fw) * 4
			copy(dst[x*4:x*4+4], src[s:s+4])
		}
	}
	h.setFrame(h.stretch, fw, fh, fw*4)
}

// poll handles the window's and the controllers' input, and a closed
// window.
func (h *host) poll() {
	for pads := h.pads.Events(); pads != nil; {
		select {
		case ev := <-pads:
			h.pads.Event(ev)
			continue
		default:
		}
		break
	}
	w := h.win
	if w == nil {
		return
	}
	for _, e := range w.take() {
		h.event(e)
	}
	select {
	case <-w.done:
		h.windowClosed()
	default:
		if w.closeReq.Load() {
			h.windowClosed()
		}
	}
}

func (h *host) windowClosed() {
	runlog.CoreLog("[doszer] the window was closed")
	runlog.Ended("the window was closed")
	h.quit = true
}

// onUI runs fn on the window's thread.
func (h *host) onUI(fn func(app *ui.App)) {
	if w := h.win; w != nil {
		w.app.Post(func() { fn(w.app) })
	}
}

// pointer is the window's drawn picture and scale, for mapping the mouse.
func (h *host) pointer() (view ui.Rect, scale float64, can bool) {
	w := h.win
	if w == nil {
		return ui.Rect{}, 1, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.view, w.scale, w.canCapture
}
