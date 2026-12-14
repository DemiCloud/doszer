package libretro

import (
	"testing"

	"github.com/DemiCloud/doszer/internal/inputscript"
)

// run ticks the script at 1000 fps (1 frame per ms) until it is done and
// returns the pointer movement given, in total, and the frames it took.
func run(t *testing.T, s *script, h *host) (x, y int32, frames int) {
	t.Helper()
	for !s.done() {
		if frames++; frames > 100000 {
			t.Fatal("script did not finish")
		}
		s.tick(h, 1000)
		x, y = x+h.accX, y+h.accY
		h.accX, h.accY = 0, 0
	}
	return
}

func TestScriptMouseTo(t *testing.T) {
	for _, c := range []struct{ x, y, wantX, wantY int32 }{
		{0, 0, -slam, -slam},
		{210, 306, -slam + 105, -slam + 153},
		{355, 451, -slam + 178, -slam + 226}, // rounds half up
	} {
		h := &host{}
		s := newScript([]inputscript.Step{{Kind: inputscript.MouseTo, X: int(c.x), Y: int(c.y)}})
		x, y, _ := run(t, s, h)
		if x != c.wantX || y != c.wantY {
			t.Errorf("(%d,%d): moved %d,%d, want %d,%d", c.x, c.y, x, y, c.wantX, c.wantY)
		}
	}
}

func TestScriptPerFrameLimit(t *testing.T) {
	h := &host{}
	s := newScript([]inputscript.Step{{Kind: inputscript.MouseTo, X: 400, Y: 300}})
	for !s.done() {
		s.tick(h, 1000)
		if h.accX < -perFrame || h.accX > perFrame || h.accY < -perFrame || h.accY > perFrame {
			t.Fatalf("moved %d,%d in one frame, limit %d", h.accX, h.accY, perFrame)
		}
		h.accX, h.accY = 0, 0
	}
}

func TestScriptButtonsKeysWait(t *testing.T) {
	h := &host{}
	var got []bool
	h.keyboard = func(down bool, key, _ uint32, _ uint16) { got = append(got, down) }
	s := newScript([]inputscript.Step{
		{Kind: inputscript.MouseDown, Button: 1},
		{Kind: inputscript.Wait, N: 10},
		{Kind: inputscript.MouseUp, Button: 1},
		{Kind: inputscript.KeyDown, Key: 13},
		{Kind: inputscript.KeyUp, Key: 13},
	})
	s.tick(h, 1000)
	if !h.buttons[1] || s.done() {
		t.Fatal("button 1 not pressed, or script done too early")
	}
	for range 10 {
		s.tick(h, 1000)
	}
	if h.buttons[1] != true {
		t.Fatal("released before the wait ended")
	}
	s.tick(h, 1000)
	if h.buttons[1] || !s.done() {
		t.Fatalf("button1=%v done=%v after the wait", h.buttons[1], s.done())
	}
	if len(got) != 2 || !got[0] || got[1] {
		t.Errorf("keyboard events = %v, want [true false]", got)
	}
}

func TestScriptWaitMode(t *testing.T) {
	h := &host{texW: 640, texH: 480}
	s := newScript([]inputscript.Step{{Kind: inputscript.WaitMode, N: 1000}, {Kind: inputscript.MouseDown, Button: 1}})
	s.tick(h, 1000)
	for range 5 {
		s.tick(h, 1000)
	}
	if h.buttons[1] {
		t.Fatal("went on before the mode changed")
	}
	h.texW = 800
	s.tick(h, 1000)
	s.tick(h, 1000)
	if !h.buttons[1] {
		t.Error("did not go on after the mode changed")
	}
}

func TestScriptNil(t *testing.T) {
	if newScript(nil) != nil || !(*script)(nil).done() {
		t.Error("an empty script should be nil and done")
	}
	(*script)(nil).tick(&host{}, 60)
}
