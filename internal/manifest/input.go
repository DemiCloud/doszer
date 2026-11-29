package manifest

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/DemiCloud/doszer/internal/padmap"
)

// inputChars are the characters [boot] input types as they are (§5.3): a
// US keyboard's, as DOSBox Pure maps them to keys without a keyboard
// layout loaded (src/dos/dos_keyboard_layout.cpp,
// DBP_DOS_KeyboardLayout_MapChar). A space isn't one: run_input stops at
// it (dosbox_pure_run.h, ProcessAutoInput), so it is written (space).
const inputChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-=[];'`\\,./!@#$%^&*)_+{}:\"~|<>?"

// checkInput checks a [boot] input string (§5.3): characters and
// commands DOSBox Pure's run_input carries out, none it would stop at.
func checkInput(s string) error {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '(' && i+1 < len(s) && s[i+1] == '(':
			i += 2 // "((" types "("
		case c == '(':
			end := strings.IndexByte(s[i:], ')')
			if end < 0 {
				return fmt.Errorf("unclosed %q", s[i:])
			}
			if err := checkInputCommand(s[i+1 : i+end]); err != nil {
				return fmt.Errorf("(%s): %w", s[i+1:i+end], err)
			}
			i += end + 1
		case c == ' ':
			return fmt.Errorf("a space is typed as (space)")
		case strings.IndexByte(inputChars, c) >= 0:
			i++
		default:
			return fmt.Errorf("%q can't be typed: use a (KEY) command", string(rune(c)))
		}
	}
	return nil
}

// checkInputCommand checks what is inside one pair of parentheses.
func checkInputCommand(cmd string) error {
	name, arg, hasArg := strings.Cut(strings.ToLower(cmd), ":")
	switch name {
	case "wait", "delay":
		if n, err := strconv.Atoi(arg); !hasArg || err != nil || n < 0 {
			return fmt.Errorf("needs milliseconds, e.g. (%s:1000)", name)
		}
	case "waitmodechange":
		if hasArg {
			return fmt.Errorf("takes no argument")
		}
	default:
		if !padmap.IsKeyName(name) {
			return fmt.Errorf("not a key name (§5.9) or wait, waitmodechange, delay")
		}
		if hasArg && arg != "down" && arg != "up" {
			return fmt.Errorf("a key takes :down or :up")
		}
	}
	return nil
}

// CheckInput checks a [boot] input string (§5.3).
func CheckInput(s string) error { return checkInput(s) }
