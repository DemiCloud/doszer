package inputscript

import "testing"

func TestParseKeys(t *testing.T) {
	steps, err := Parse("a(enter)(wait:10)", false)
	if err != nil || len(steps) == 0 {
		t.Fatalf("Parse: %v, %v", steps, err)
	}
	if HasMouse(steps) {
		t.Fatal("keys reported as mouse")
	}
}

func TestParseMouse(t *testing.T) {
	steps, err := Parse("(mouse:210,306)(click)(click:right)(doubleclick)", true)
	if err != nil {
		t.Fatal(err)
	}
	if !HasMouse(steps) {
		t.Fatal("mouse steps not found")
	}
	if steps[0].Kind != MouseTo || steps[0].X != 210 || steps[0].Y != 306 {
		t.Fatalf("first step = %+v", steps[0])
	}
}

func TestMouseRefused(t *testing.T) {
	if err := Check("(click)", false); err == nil {
		t.Fatal("click accepted without a mouse")
	}
	if err := Check("(mouse:1,2)", false); err == nil {
		t.Fatal("mouse accepted without a mouse")
	}
}

func TestBadCommands(t *testing.T) {
	for _, s := range []string{"(mouse:1)", "(mouse:a,b)", "(click:left2)", "(nosuch)", "(wait:x)"} {
		if err := Check(s, true); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestDisc(t *testing.T) {
	steps, err := Parse("(disc:2)", true)
	if err != nil || len(steps) != 1 || steps[0].Kind != Disc || steps[0].N != 2 || !HasMouse(steps) {
		t.Fatalf("Parse = %+v, %v", steps, err)
	}
	for _, s := range []string{"(disc)", "(disc:0)", "(disc:x)"} {
		if Check(s, true) == nil {
			t.Errorf("%q accepted", s)
		}
	}
	if Check("(disc:2)", false) == nil {
		t.Error("(disc:2) accepted outside install.input")
	}
}
