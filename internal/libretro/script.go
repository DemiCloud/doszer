package libretro

import (
	"github.com/DemiCloud/doszer/internal/inputscript"
)

// slam is how far the pointer is first moved up and left, in the units the
// core is given, to reach the corner whatever it was.
const slam = 4000

// perFrame is the most movement given to the core in one frame, on each
// axis (a core reads it as an int16).
const perFrame = 60

// MouseScale is the units the core is given for a guest pixel: what the
// guest's pointer moves for one unit of relative movement.
var MouseScale = 0.5

// script runs an input script (spec §5.14) from the frame loop: keys and
// mouse the way a window's events give them, timed in emulated frames.
type script struct {
	steps    []inputscript.Step
	next     int
	wait     int // frames still to let pass
	pendX    int // relative movement still to give
	pendY    int
	toX, toY int    // where the pointer goes once it is at the corner
	cornered bool   // the corner is reached; toX, toY follows
	modeW    uint32 // the size a WaitMode waits to change
	modeH    uint32
	modeLeft int  // frames a WaitMode may still wait; 0 when not waiting
	insert   bool // a disc is ejected and goes in once wait has passed
}

func newScript(steps []inputscript.Step) *script {
	if len(steps) == 0 {
		return nil
	}
	return &script{steps: steps}
}

// done reports whether every step was carried out.
func (s *script) done() bool {
	return s == nil || (s.next >= len(s.steps) && s.wait == 0 && !s.insert && s.pendX == 0 && s.pendY == 0 && !s.cornered)
}

// tick carries out what is due on one frame.
func (s *script) tick(h *host, fps float64) {
	if s == nil {
		return
	}
	if s.pendX != 0 || s.pendY != 0 {
		dx, dy := clamp(s.pendX), clamp(s.pendY)
		h.accX += int32(dx)
		h.accY += int32(dy)
		s.pendX -= dx
		s.pendY -= dy
		if s.pendX == 0 && s.pendY == 0 && s.cornered {
			s.cornered = false
			s.pendX, s.pendY = s.toX, s.toY
		}
		return
	}
	if s.wait > 0 {
		s.wait--
		return
	}
	if s.insert {
		s.insert = false
		h.insertDisc()
	}
	if s.modeLeft > 0 {
		s.modeLeft--
		if h.texW != s.modeW || h.texH != s.modeH {
			s.modeLeft = 0
		}
		return
	}
	frames := func(ms int) int { return int(float64(ms)*fps/1000 + 0.5) }
	for s.next < len(s.steps) {
		st := s.steps[s.next]
		s.next++
		switch st.Kind {
		case inputscript.KeyDown, inputscript.KeyUp:
			down := st.Kind == inputscript.KeyDown
			if st.Key < retrokLast {
				h.keys[st.Key] = down
			}
			if h.keyboard != nil {
				h.keyboard(down, st.Key, 0, 0)
			}
		case inputscript.Wait:
			if s.wait = frames(st.N); s.wait > 0 {
				return
			}
		case inputscript.WaitMode:
			s.modeW, s.modeH = h.texW, h.texH
			if s.modeLeft = frames(st.N); s.modeLeft > 0 {
				return
			}
		case inputscript.MouseTo:
			// The core is given relative movement only: the corner first,
			// then out to the pixel.
			s.pendX, s.pendY = -slam, -slam
			s.toX, s.toY = int(float64(st.X)*MouseScale+0.5), int(float64(st.Y)*MouseScale+0.5)
			s.cornered = true
			return
		case inputscript.Disc:
			if h.ejectDisc(st.N) {
				// The core gets frames with the tray open, as a person's
				// swap gives it, before the new disc goes in.
				s.insert = true
				s.wait = frames(2000)
				return
			}
		case inputscript.MouseDown, inputscript.MouseUp:
			if st.Button > 0 && st.Button < len(h.buttons) {
				h.buttons[st.Button] = st.Kind == inputscript.MouseDown
			}
		}
	}
}

func clamp(v int) int {
	return min(max(v, -perFrame), perFrame)
}
