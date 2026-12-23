package libretro

import (
	"fmt"
	"math"
	"time"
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

// barField is one field: its text, colour, and the widest text it is
// sized for.
type barField struct {
	text, widest string
	c            rgb
}

// statusBar is the bar's state: what it shows.
type statusBar struct {
	core    string // DOSBox Pure's name and version
	system  string // what boots, from Config.System
	machine string // CPU and RAM (machineText)

	runs     int       // frames run since since
	since    time.Time // start of the current measurement
	fps      float64   // frames run a second, last measured
	measured bool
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
	if m := h.machineField(); m != "" {
		right = append(right, barField{m, "", barMuted})
	}
	if h.texW > 0 {
		right = append(right, barField{fmt.Sprintf("%d×%d", h.texW, h.texH), "", barMuted})
	}
	if h.status.core != "" {
		right = append(right, barField{h.status.core, "", barMuted})
	}
	return left, right
}
