package libretro

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/DemiCloud/doszer/internal/sdl"
)

// The status bar along the window's bottom, hidden in fullscreen: the
// session's state, speed, disc and mouse on the left, the game's
// CPU and RAM, resolution and the core on the right. Each field has a fixed width, so
// nothing moves as values change. Sizes are logical pixels.
const (
	barHeight = 22
	barText   = 12
	barPad    = 8
	barGap    = 9 // either side of a separator
)

type rgb struct{ r, g, b uint8 }

var (
	barBackground = rgb{22, 22, 24}
	barLine       = rgb{70, 70, 76}
	barMuted      = rgb{160, 160, 168}
	barAccent     = rgb{90, 160, 250}
)

var barFont, _ = opentype.Parse(goregular.TTF)

// barField is one field: its text, colour, and the widest text it is
// sized for.
type barField struct {
	text, widest string
	c            rgb
}

type barTexture struct {
	t    uintptr
	w, h int32
}

// statusBar is the bar's state: what it shows, and its rendered text.
type statusBar struct {
	core    string // DOSBox Pure's name and version
	system  string // what boots, from Config.System
	machine string // CPU and RAM (machineText)

	runs      int       // frames run since since
	since     time.Time // start of the current measurement
	fps       float64   // frames run a second, last measured
	measured  bool
	scale     float64
	face      font.Face
	faceScale float64
	texts     map[string]*barTexture
}

// counted records one frame run, and measures the rate every half
// second.
func (s *statusBar) counted(now time.Time) {
	if s.since.IsZero() {
		s.since = now
	}
	s.runs++
	if d := now.Sub(s.since); d >= time.Second/2 {
		s.fps = float64(s.runs) / d.Seconds()
		s.runs, s.since, s.measured = 0, now, true
	}
}

// reset restarts the measurement (after a pause).
func (s *statusBar) reset() { s.runs, s.since, s.measured = 0, time.Time{}, false }

// fields are the bar's left and right fields, as they are now.
func (h *host) fields() (left, right []barField) {
	state := barField{"Running", "Fast-forward", barMuted}
	switch {
	case h.abort != nil:
		state.text, state.c = "Aborted", barAccent
	case h.paused:
		state.text, state.c = "Paused", barAccent
	case h.fast:
		state.text, state.c = "Fast-forward", barAccent
	}
	speed := barField{"", "9999.9 FPS (9999%)", barMuted}
	if !h.paused && h.status.measured {
		speed.text = fmt.Sprintf("%.1f FPS", h.status.fps)
		if h.av.FPS > 0 {
			speed.text += fmt.Sprintf(" (%.0f%%)", 100*h.status.fps/h.av.FPS)
		}
	}
	mouse := barField{"Mouse free", "Mouse captured (Ctrl+F10)", barMuted}
	if h.captured {
		mouse.text = "Mouse captured (Ctrl+F10)"
	}
	left = []barField{state, speed}
	if h.disk.registered {
		if list, slot := h.disk.discs(); len(list) > 1 {
			left = append(left, barField{fmt.Sprintf("Disc %d of %d", slot+1, len(list)), "Disc 99 of 99", barMuted})
		}
	}
	left = append(left, mouse, barField{fmt.Sprintf("%.0f, %.0f", math.Floor(h.posX), math.Floor(h.posY)), "-0000, -0000", barMuted})
	if h.status.system != "" {
		right = append(right, barField{"Runtime: " + h.status.system, "", barMuted})
	}
	if h.status.machine != "" {
		right = append(right, barField{h.status.machine, "", barMuted})
	}
	if h.texW > 0 {
		right = append(right, barField{fmt.Sprintf("%d×%d", h.texW, h.texH), "", barMuted})
	}
	if h.status.core != "" {
		right = append(right, barField{h.status.core, "", barMuted})
	}
	return left, right
}

// uiScale is the size of a logical pixel in output pixels: the high-DPI
// ratio, and on Windows (per-monitor DPI aware) the display's scale.
func (h *host) uiScale() float64 {
	var ww, wh, ow, oh int32
	sdl.GetWindowSize(h.window, &ww, &wh)
	sdl.GetRendererOutputSize(h.renderer, &ow, &oh)
	scale := 1.0
	if ww > 0 {
		scale = float64(ow) / float64(ww)
	}
	return scale * displayScale(sdl.GetWindowDisplayIndex(h.window))
}

// displayScale is display i's scale where window sizes are in pixels
// (Windows, per-monitor DPI aware); 1 elsewhere, where SDL scales them.
func displayScale(i int32) float64 {
	if runtime.GOOS != "windows" {
		return 1
	}
	var d, hd, vd float32
	if sdl.GetDisplayDPI(i, &d, &hd, &vd) == 0 && hd > 0 {
		return float64(hd) / 96
	}
	return 1
}

// barPixels is the bar's height in output pixels, 0 in fullscreen.
func (h *host) barPixels() int32 {
	if h.fullscreen {
		return 0
	}
	h.status.scale = h.uiScale()
	return int32(math.Round(barHeight * h.status.scale))
}

// drawBar draws the bar in the bottom bh pixels of an ow x oh output.
func (h *host) drawBar(ow, oh, bh int32) {
	s := &h.status
	r := h.renderer
	px := func(n float64) int32 { return int32(math.Round(n * s.scale)) }
	fill(r, 0, oh-bh, ow, bh, barBackground)
	fill(r, 0, oh-bh, ow, max(1, px(0.5)), barLine)
	left, right := h.fields()
	y := oh - bh
	x := px(barPad)
	for i, f := range left {
		if i > 0 {
			x += px(barGap)
			fill(r, x, y+bh/4, max(1, px(1)), bh/2, barLine)
			x += px(barGap)
		}
		h.barText(f.text, x, y, bh, f.c)
		x += max(h.textWidth(f.text), h.textWidth(f.widest))
	}
	x = ow - px(barPad)
	for i := len(right) - 1; i >= 0; i-- {
		f := right[i]
		x -= h.textWidth(f.text)
		h.barText(f.text, x, y, bh, f.c)
		if i > 0 {
			x -= px(barGap)
			fill(r, x, y+bh/4, max(1, px(1)), bh/2, barLine)
			x -= px(barGap)
		}
	}
}

func fill(r uintptr, x, y, w, h int32, c rgb) {
	sdl.SetRenderDrawColor(r, c.r, c.g, c.b, 255)
	sdl.RenderFillRect(r, &sdl.Rect{X: x, Y: y, W: w, H: h})
}

// barFace is the bar's font at the current scale.
func (h *host) barFace() font.Face {
	s := &h.status
	if s.face == nil || s.faceScale != s.scale {
		s.clearTexts()
		f, err := opentype.NewFace(barFont, &opentype.FaceOptions{Size: math.Round(barText * s.scale), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			panic(err) // the embedded Go font always parses
		}
		s.face, s.faceScale = f, s.scale
	}
	return s.face
}

func (h *host) textWidth(t string) int32 {
	if t == "" {
		return 0
	}
	return int32(font.MeasureString(h.barFace(), t).Ceil())
}

// barText draws t at x, centred in the bar's height bh from y.
func (h *host) barText(t string, x, y, bh int32, c rgb) {
	if t == "" {
		return
	}
	face := h.barFace()
	s := &h.status
	tex, ok := s.texts[t]
	if !ok {
		if len(s.texts) > 64 { // FPS changes: don't keep every value
			s.clearTexts()
		}
		tex = renderBarText(h.renderer, face, t)
		if s.texts == nil {
			s.texts = map[string]*barTexture{}
		}
		s.texts[t] = tex
	}
	if tex == nil {
		return
	}
	sdl.SetTextureColorMod(tex.t, c.r, c.g, c.b)
	dst := sdl.Rect{X: x, Y: y + (bh-tex.h)/2, W: tex.w, H: tex.h}
	sdl.RenderCopy(h.renderer, tex.t, nil, unsafe.Pointer(&dst))
}

func renderBarText(r uintptr, face font.Face, t string) *barTexture {
	m := face.Metrics()
	w, ht := font.MeasureString(face, t).Ceil(), (m.Ascent + m.Descent).Ceil()
	if w <= 0 || ht <= 0 {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, ht))
	d := font.Drawer{Dst: img, Src: image.NewUniform(color.White), Face: face, Dot: fixed.Point26_6{Y: m.Ascent}}
	d.DrawString(t)
	tex := sdl.CreateTexture(r, sdl.PixelFormatABGR8888, 0, int32(w), int32(ht))
	if tex == 0 {
		return nil
	}
	sdl.UpdateTexture(tex, nil, unsafe.Pointer(&img.Pix[0]), int32(img.Stride))
	sdl.SetTextureBlendMode(tex, sdl.BlendModeBlend)
	return &barTexture{t: tex, w: int32(w), h: int32(ht)}
}

func (s *statusBar) clearTexts() {
	for _, t := range s.texts {
		if t != nil {
			sdl.DestroyTexture(t.t)
		}
	}
	s.texts = nil
}
