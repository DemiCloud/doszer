// Package gamepad reads game controllers through DemiGlass's gamepad
// package, for the built-in player (libretro's RetroPad, by port) and the
// window's gamepad editor (which control a press means). Buttons are
// positional - the standard layout's A is the bottom face button on any
// controller, which is the RetroPad's B (libretro.h,
// RETRO_DEVICE_ID_JOYPAD_*) and [[input.pad]]'s b (spec §5.9) - so a
// Nintendo controller's labels don't swap them.
package gamepad

import (
	gp "github.com/DemiCloud/DemiGlass/gamepad"
)

// TriggerDown is how far a trigger (0 to 32767) goes before it counts as
// pressed: the RetroPad's L2 and R2 are buttons too.
const TriggerDown = 8192

// retroButtons are the RetroPad's buttons by ID (B, Y, Select, Start, Up,
// Down, Left, Right, A, X, L, R, L2, R2, L3, R3) as standard buttons; -1
// for L2 and R2, which are triggers.
var retroButtons = [16]int{
	int(gp.ButtonA), int(gp.ButtonX), int(gp.ButtonBack), int(gp.ButtonStart),
	int(gp.ButtonDPadUp), int(gp.ButtonDPadDown), int(gp.ButtonDPadLeft), int(gp.ButtonDPadRight),
	int(gp.ButtonB), int(gp.ButtonY), int(gp.ButtonLeftShoulder), int(gp.ButtonRightShoulder),
	-1, -1, int(gp.ButtonLeftStick), int(gp.ButtonRightStick),
}

// controlButtons are [[input.pad]]'s controls by standard button.
var controlButtons = map[gp.Button]string{
	gp.ButtonA: "b", gp.ButtonB: "a", gp.ButtonX: "y", gp.ButtonY: "x",
	gp.ButtonBack: "select", gp.ButtonStart: "start",
	gp.ButtonLeftStick: "l3", gp.ButtonRightStick: "r3",
	gp.ButtonLeftShoulder: "l", gp.ButtonRightShoulder: "r",
	gp.ButtonDPadUp: "up", gp.ButtonDPadDown: "down", gp.ButtonDPadLeft: "left", gp.ButtonDPadRight: "right",
}

// controlAxes are [[input.pad]]'s controls by axis: the negative
// direction's, then the positive's (a trigger has only the latter).
var controlAxes = map[gp.Axis][2]string{
	gp.AxisLeftX: {"lstick_left", "lstick_right"}, gp.AxisLeftY: {"lstick_up", "lstick_down"},
	gp.AxisRightX: {"rstick_left", "rstick_right"}, gp.AxisRightY: {"rstick_up", "rstick_down"},
	gp.AxisLeftTrigger: {"", "l2"}, gp.AxisRightTrigger: {"", "r2"},
}

// Event is a controller event, as the Set's Events channel delivers it.
type Event = gp.Event

// Pad is a connected controller.
type Pad struct {
	ID   gp.ID
	Name string
	m    *gp.Manager
	zone [6]int8 // per axis, the side it last crossed half-way on: -1, 0, 1
}

// Set is the controllers connected, in the order they were: port 1
// first. Pads and the Pad methods are for one goroutine; Events is the
// way to hear of changes from another.
type Set struct {
	Pads []*Pad
	m    *gp.Manager
}

// Open starts reading controllers and lists those already connected; more
// arrive through Event. A system without one is no error: no pads.
func Open() *Set {
	s := &Set{m: gp.Open()}
	s.sync()
	return s
}

// Events delivers controller changes; pass each to Event and Control. Nil
// (blocks forever) for a Set that was not opened.
func (s *Set) Events() <-chan Event {
	if s == nil || s.m == nil {
		return nil
	}
	return s.m.Events()
}

// sync makes Pads match the manager's, keeping the Pads already listed.
func (s *Set) sync() bool {
	if s.m == nil {
		return false
	}
	var pads []*Pad
	changed := false
	for _, info := range s.m.Pads() {
		if p := s.byID(info.ID); p != nil {
			pads = append(pads, p)
			continue
		}
		name := info.Name
		if name == "" {
			name = "Controller"
		}
		pads = append(pads, &Pad{ID: info.ID, Name: name, m: s.m})
		changed = true
	}
	if len(pads) != len(s.Pads) {
		changed = true
	}
	s.Pads = pads
	return changed
}

// Close stops reading controllers.
func (s *Set) Close() {
	if s == nil || s.m == nil {
		return
	}
	s.m.Close()
	s.Pads = nil
	s.m = nil
}

// Event follows controllers connected and disconnected, reporting
// whether the set changed.
func (s *Set) Event(e Event) bool {
	if s == nil {
		return false
	}
	switch e.Kind {
	case gp.EventConnected, gp.EventDisconnected:
		return s.sync()
	}
	return false
}

// Port is the controller on port n (0 for port 1), or nil.
func (s *Set) Port(n int) *Pad {
	if s == nil || n < 0 || n >= len(s.Pads) {
		return nil
	}
	return s.Pads[n]
}

func (p *Pad) button(b gp.Button) bool { return p.m.Button(p.ID, b) }

func (p *Pad) axis(a gp.Axis) int16 { return p.m.Axis(p.ID, a) }

// RetroButton reports whether the RetroPad button id is pressed.
func (p *Pad) RetroButton(id uint32) bool {
	if id >= 16 {
		return false
	}
	switch id {
	case 12:
		return p.axis(gp.AxisLeftTrigger) >= TriggerDown
	case 13:
		return p.axis(gp.AxisRightTrigger) >= TriggerDown
	}
	return p.button(gp.Button(retroButtons[id]))
}

// RetroAnalog is the RetroPad analog value libretro asks for: a stick's
// axis (index 0 left, 1 right; id 0 X, 1 Y), or an analog button's
// pressure (index 2: the triggers, L2 and R2; 0 for any other, which
// makes a core fall back to the button).
func (p *Pad) RetroAnalog(index, id uint32) int16 {
	switch index {
	case 0, 1:
		if id > 1 {
			return 0
		}
		return analog(p.axis(gp.Axis(index*2 + id)))
	case 2:
		switch id {
		case 12:
			return p.axis(gp.AxisLeftTrigger)
		case 13:
			return p.axis(gp.AxisRightTrigger)
		}
	}
	return 0
}

// analog is a stick value in libretro's range, -0x7fff to 0x7fff
// (libretro.h, RETRO_DEVICE_ANALOG): -32768, a stick pushed all the way up
// or left, read as released in DOSBox Pure - a value negated there stays
// -32768 in 16 bits.
func analog(v int16) int16 {
	if v < -0x7fff {
		return -0x7fff
	}
	return v
}

// Pressed reports whether [[input.pad]]'s control is held now: a button,
// a trigger past TriggerDown, or a stick half-way in its direction.
func (p *Pad) Pressed(control string) bool {
	for b, c := range controlButtons {
		if c == control {
			return p.button(b)
		}
	}
	for axis, cs := range controlAxes {
		v := p.axis(axis)
		switch control {
		case cs[0]:
			return v <= -16384
		case cs[1]:
			if axis == gp.AxisLeftTrigger || axis == gp.AxisRightTrigger {
				return v >= TriggerDown
			}
			return v >= 16384
		}
	}
	return false
}

// Control is the [[input.pad]] control an event presses, or "": a button
// going down, a stick crossing half-way into a direction, a trigger
// crossing TriggerDown. A stick or trigger is reported once per
// crossing, not for every movement past it.
func (s *Set) Control(e Event) (pad *Pad, control string) {
	if s == nil {
		return nil, ""
	}
	switch e.Kind {
	case gp.EventButton:
		p := s.byID(e.ID)
		if c, ok := controlButtons[e.Button]; ok && p != nil && e.Pressed {
			return p, c
		}
	case gp.EventAxis:
		p := s.byID(e.ID)
		cs, ok := controlAxes[e.Axis]
		if p == nil || !ok || int(e.Axis) >= len(p.zone) {
			return nil, ""
		}
		limit := int16(16384)
		if e.Axis == gp.AxisLeftTrigger || e.Axis == gp.AxisRightTrigger {
			limit = TriggerDown
		}
		zone := int8(0)
		switch {
		case e.Value >= limit:
			zone = 1
		case e.Value <= -limit:
			zone = -1
		}
		was := p.zone[e.Axis]
		p.zone[e.Axis] = zone
		if zone == was || zone == 0 {
			return nil, ""
		}
		if zone < 0 {
			return p, cs[0]
		}
		return p, cs[1]
	}
	return nil, ""
}

func (s *Set) byID(id gp.ID) *Pad {
	for _, p := range s.Pads {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Stick is a stick's position, each axis -1 to 1 (left and up negative):
// the left stick's, or the right's.
func (p *Pad) Stick(left bool) (x, y float64) {
	ax, ay := gp.AxisLeftX, gp.AxisLeftY
	if !left {
		ax, ay = gp.AxisRightX, gp.AxisRightY
	}
	return float64(p.axis(ax)) / 32768, float64(p.axis(ay)) / 32768
}

// Trigger is how far a trigger is pulled, 0 to 1: the left's, or the
// right's.
func (p *Pad) Trigger(left bool) float64 {
	a := gp.AxisLeftTrigger
	if !left {
		a = gp.AxisRightTrigger
	}
	return float64(p.axis(a)) / 32767
}
