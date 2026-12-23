package gamepad

import (
	"testing"

	gp "github.com/DemiCloud/DemiGlass/gamepad"

	"github.com/DemiCloud/doszer/internal/padmap"
)

// The player's RetroPad buttons and the editor's controls agree: the DemiGlass
// button behind RetroPad ID i is the control [[input.pad]] lists at i
// (padmap.Controls is in RetroPad ID order), and A is the bottom button
// (the RetroPad's B).
func TestTablesAgree(t *testing.T) {
	for id, b := range retroButtons {
		want := padmap.Controls[id]
		if b < 0 {
			if want != "l2" && want != "r2" {
				t.Errorf("RetroPad %d (%s) has no standard button", id, want)
			}
			continue
		}
		if got := controlButtons[gp.Button(b)]; got != want {
			t.Errorf("RetroPad %d: standard button %d is control %q, want %q", id, b, got, want)
		}
	}
	if controlButtons[gp.ButtonA] != "b" || controlButtons[gp.ButtonB] != "a" {
		t.Error("face buttons not positional")
	}
	seen := map[string]bool{}
	for _, c := range controlButtons {
		seen[c] = true
	}
	for _, cs := range controlAxes {
		for _, c := range cs {
			if c != "" {
				seen[c] = true
			}
		}
	}
	for _, c := range padmap.Controls {
		if !seen[c] {
			t.Errorf("control %s: no button or axis gives it", c)
		}
	}
}

func TestAnalog(t *testing.T) {
	for _, c := range []struct{ in, want int16 }{
		{-32768, -32767}, {-32767, -32767}, {0, 0}, {32767, 32767}, {-12000, -12000},
	} {
		if got := analog(c.in); got != c.want {
			t.Errorf("analog(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}
