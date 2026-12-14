package inputscript

import "strings"

// Key codes are libretro's RETROK_* (libretro.h, enum retro_key).
const (
	keyShift = 304
	retrok9  = '9'
)

// namedKeys maps a §5.9 keyboard action's name to its RETROK_* code.
var namedKeys = func() map[string]uint32 {
	m := map[string]uint32{
		"esc": 27, "tab": 9, "backspace": 8, "enter": 13, "space": 32,
		"leftalt": 308, "rightalt": 307, "leftctrl": 306, "rightctrl": 305,
		"leftshift": 304, "rightshift": 303,
		"capslock": 301, "scrolllock": 302, "numlock": 300,
		"grave": 96, "minus": 45, "equals": 61, "backslash": 92,
		"leftbracket": 91, "rightbracket": 93, "semicolon": 59, "quote": 39,
		"period": 46, "comma": 44, "slash": 47, "extra_lt_gt": 60,
		"printscreen": 316, "pause": 19,
		"insert": 277, "home": 278, "pageup": 280, "delete": 127, "end": 279, "pagedown": 281,
		"left": 276, "up": 273, "down": 274, "right": 275,
		"kpdivide": 267, "kpmultiply": 268, "kpminus": 269, "kpplus": 270,
		"kpenter": 271, "kpperiod": 266,
	}
	for c := 'a'; c <= 'z'; c++ {
		m[string(c)] = uint32(c)
	}
	for c := '0'; c <= '9'; c++ {
		m[string(c)] = uint32(c)
		m["kp"+string(c)] = 256 + uint32(c-'0')
	}
	for i := 1; i <= 12; i++ {
		m["f"+itoa(i)] = 281 + uint32(i)
	}
	return m
}()

func itoa(i int) string {
	if i >= 10 {
		return string(rune('0'+i/10)) + string(rune('0'+i%10))
	}
	return string(rune('0' + i))
}

// shifted are the characters typed with Shift, by the key they share.
const shifted = `!1@2#3$4%5^6&7*8)0_-+={[}]:;"'~` + "`" + `|\<,>.?/`

// charKey is the key that types c, and whether Shift is held.
func charKey(c byte) (key uint32, shift bool) {
	if c >= 'A' && c <= 'Z' {
		return uint32(c) + 32, true
	}
	if i := strings.IndexByte(shifted, c); i >= 0 && i%2 == 0 {
		return uint32(shifted[i+1]), true
	}
	return uint32(c), false
}
