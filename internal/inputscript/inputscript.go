// Package inputscript parses an input string (spec §5.3, and §5.14's mouse
// commands) into the steps a host carries out: key presses, waits and
// mouse moves and clicks.
package inputscript

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/DemiCloud/doszer/internal/padmap"
)

// inputChars are the characters an input types as they are (§5.3): a US
// keyboard's, as DOSBox Pure maps them to keys without a keyboard layout
// loaded (src/dos/dos_keyboard_layout.cpp, DBP_DOS_KeyboardLayout_MapChar).
// A space isn't one: run_input stops at it (dosbox_pure_run.h,
// ProcessAutoInput), so it is written (space).
const inputChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-=[];'`\\,./!@#$%^&*)_+{}:\"~|<>?"

// Kind is what a Step does.
type Kind int

const (
	KeyDown   Kind = iota // press Key
	KeyUp                 // release Key
	Wait                  // let N milliseconds of emulated time pass
	WaitMode              // wait for the video mode to change, N ms at most
	MouseTo               // move the pointer to X, Y in guest pixels
	MouseDown             // press Button (1 left, 2 middle, 3 right)
	MouseUp               // release Button
	Disc                  // put disc N (counting from 1) in the first disc drive
)

// Step is one action of a script.
type Step struct {
	Kind   Kind
	Key    uint32 // a RETROK_* code
	N      int    // ms
	X, Y   int
	Button int
}

const (
	defaultDelay = 70 // ms between keys until (delay:N) sets it
	keyHold      = 40 // ms a key is held
	clickHold    = 100
	modeLimit    = 30000
	maxPixel     = 100000
)

// Parse parses s. With mouse, the mouse commands of §5.14 are allowed.
func Parse(s string, mouse bool) ([]Step, error) {
	var out []Step
	delay := defaultDelay
	tap := func(key uint32) {
		out = append(out, Step{Kind: KeyDown, Key: key}, Step{Kind: Wait, N: keyHold},
			Step{Kind: KeyUp, Key: key}, Step{Kind: Wait, N: delay})
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '(' && i+1 < len(s) && s[i+1] == '(':
			out = append(out, Step{Kind: KeyDown, Key: keyShift})
			tap(retrok9)
			out = append(out, Step{Kind: KeyUp, Key: keyShift})
			i += 2 // "((" types "("
		case c == '(':
			end := strings.IndexByte(s[i:], ')')
			if end < 0 {
				return nil, fmt.Errorf("unclosed %q", s[i:])
			}
			cmd := s[i+1 : i+end]
			steps, d, err := command(cmd, mouse, delay)
			if err != nil {
				return nil, fmt.Errorf("(%s): %w", cmd, err)
			}
			out = append(out, steps...)
			delay = d
			i += end + 1
		case c == ' ':
			return nil, fmt.Errorf("a space is typed as (space)")
		case strings.IndexByte(inputChars, c) >= 0:
			key, shift := charKey(c)
			if shift {
				out = append(out, Step{Kind: KeyDown, Key: keyShift})
			}
			tap(key)
			if shift {
				out = append(out, Step{Kind: KeyUp, Key: keyShift})
			}
			i++
		default:
			return nil, fmt.Errorf("%q can't be typed: use a (KEY) command", string(rune(c)))
		}
	}
	return out, nil
}

// Check checks s as Parse does.
func Check(s string, mouse bool) error {
	_, err := Parse(s, mouse)
	return err
}

// HasMouse reports whether steps need the host to act on the guest itself:
// move or click the mouse, or change the disc.
func HasMouse(steps []Step) bool {
	for _, st := range steps {
		if st.Kind == MouseTo || st.Kind == MouseDown || st.Kind == MouseUp || st.Kind == Disc {
			return true
		}
	}
	return false
}

// command carries out what is inside one pair of parentheses; it returns
// the key delay in force after it.
func command(cmd string, mouse bool, delay int) ([]Step, int, error) {
	name, arg, hasArg := strings.Cut(strings.ToLower(cmd), ":")
	switch name {
	case "wait", "delay":
		n, err := strconv.Atoi(arg)
		if !hasArg || err != nil || n < 0 {
			return nil, delay, fmt.Errorf("needs milliseconds, e.g. (%s:1000)", name)
		}
		if name == "delay" {
			return nil, n, nil
		}
		return []Step{{Kind: Wait, N: n}}, delay, nil
	case "waitmodechange":
		if hasArg {
			return nil, delay, fmt.Errorf("takes no argument")
		}
		return []Step{{Kind: WaitMode, N: modeLimit}}, delay, nil
	case "disc":
		n, err := strconv.Atoi(arg)
		if !mouse {
			return nil, delay, fmt.Errorf("(disc) is only for install.input (§5.14)")
		}
		if !hasArg || err != nil || n < 1 {
			return nil, delay, fmt.Errorf("needs a disc number from 1, e.g. (disc:2)")
		}
		return []Step{{Kind: Disc, N: n}}, delay, nil
	case "mouse", "click", "doubleclick":
		if !mouse {
			return nil, delay, fmt.Errorf("a mouse command is only for install.input (§5.14)")
		}
		steps, err := mouseCommand(name, arg, hasArg)
		return steps, delay, err
	}
	if !padmap.IsKeyName(name) {
		return nil, delay, fmt.Errorf("not a key name (§5.9) or wait, waitmodechange, delay")
	}
	key := namedKeys[name]
	switch {
	case !hasArg:
		return []Step{{Kind: KeyDown, Key: key}, {Kind: Wait, N: keyHold},
			{Kind: KeyUp, Key: key}, {Kind: Wait, N: delay}}, delay, nil
	case arg == "down":
		return []Step{{Kind: KeyDown, Key: key}}, delay, nil
	case arg == "up":
		return []Step{{Kind: KeyUp, Key: key}}, delay, nil
	}
	return nil, delay, fmt.Errorf("a key takes :down or :up")
}

func mouseCommand(name, arg string, hasArg bool) ([]Step, error) {
	click := func(b int) []Step {
		return []Step{{Kind: MouseDown, Button: b}, {Kind: Wait, N: clickHold},
			{Kind: MouseUp, Button: b}, {Kind: Wait, N: clickHold}}
	}
	switch name {
	case "mouse":
		xs, ys, ok := strings.Cut(arg, ",")
		x, e1 := strconv.Atoi(xs)
		y, e2 := strconv.Atoi(ys)
		if !hasArg || !ok || e1 != nil || e2 != nil || x < 0 || y < 0 || x > maxPixel || y > maxPixel {
			return nil, fmt.Errorf("needs pixels, e.g. (mouse:320,240)")
		}
		return []Step{{Kind: MouseTo, X: x, Y: y}}, nil
	case "doubleclick":
		if hasArg {
			return nil, fmt.Errorf("takes no argument")
		}
		return append(click(1), click(1)...), nil
	}
	switch {
	case !hasArg, arg == "left":
		return click(1), nil
	case arg == "middle":
		return click(2), nil
	case arg == "right":
		return click(3), nil
	}
	return nil, fmt.Errorf("a button is left, middle or right")
}
