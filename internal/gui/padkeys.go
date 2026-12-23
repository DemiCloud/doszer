package gui

import "strings"

// scancodeActions are DOSBox Pure's keyboard actions (spec §5.9) by the
// USB HID usage (scancode) of the key that types them on a PC keyboard: what the
// gamepad editor's Press key adds.
var scancodeActions = func() map[int32]string {
	m := map[int32]string{
		40: "enter", 41: "esc", 42: "backspace", 43: "tab", 44: "space",
		45: "minus", 46: "equals", 47: "leftbracket", 48: "rightbracket", 49: "backslash",
		51: "semicolon", 52: "quote", 53: "grave", 54: "comma", 55: "period", 56: "slash",
		57: "capslock", 70: "printscreen", 71: "scrolllock", 72: "pause",
		73: "insert", 74: "home", 75: "pageup", 76: "delete", 77: "end", 78: "pagedown",
		79: "right", 80: "left", 81: "down", 82: "up",
		83: "numlock", 84: "kpdivide", 85: "kpmultiply", 86: "kpminus", 87: "kpplus", 88: "kpenter",
		98: "kp0", 99: "kpperiod", 100: "extra_lt_gt",
		224: "leftctrl", 225: "leftshift", 226: "leftalt", 228: "rightctrl", 229: "rightshift", 230: "rightalt",
	}
	for i := int32(0); i < 26; i++ {
		m[4+i] = string(rune('a' + i)) // SDL_SCANCODE_A..Z
	}
	for i := int32(0); i < 9; i++ {
		m[30+i] = string(rune('1' + i)) // SDL_SCANCODE_1..9
		m[89+i] = "kp" + string(rune('1'+i))
	}
	m[39] = "0"
	for i := int32(0); i < 12; i++ {
		m[58+i] = "f" + itoa(int(i+1)) // SDL_SCANCODE_F1..F12
	}
	return m
}()

// actionNames are how the gamepad editor shows actions (spec §5.9) in a
// binding with no label: keys as their keycaps read, the rest in words.
// An action not here (a letter, a digit, f1-f12) shows uppercased.
var actionNames = map[string]string{
	"esc": "Esc", "tab": "Tab", "backspace": "Backspace", "enter": "Enter", "space": "Space",
	"leftalt": "Left Alt", "rightalt": "Right Alt", "leftctrl": "Left Ctrl", "rightctrl": "Right Ctrl",
	"leftshift": "Left Shift", "rightshift": "Right Shift",
	"capslock": "Caps Lock", "scrolllock": "Scroll Lock", "numlock": "Num Lock",
	"grave": "`", "minus": "-", "equals": "=", "backslash": `\`, "leftbracket": "[", "rightbracket": "]",
	"semicolon": ";", "quote": "'", "period": ".", "comma": ",", "slash": "/", "extra_lt_gt": "<>",
	"printscreen": "Print Screen", "pause": "Pause",
	"insert": "Insert", "home": "Home", "pageup": "Page Up", "delete": "Delete", "end": "End", "pagedown": "Page Down",
	"left": "←", "up": "↑", "down": "↓", "right": "→",
	"kpdivide": "Keypad /", "kpmultiply": "Keypad *", "kpminus": "Keypad -", "kpplus": "Keypad +",
	"kpenter": "Keypad Enter", "kpperiod": "Keypad .",
	"mouse_move_up": "Mouse ↑", "mouse_move_down": "Mouse ↓", "mouse_move_left": "Mouse ←", "mouse_move_right": "Mouse →",
	"mouse_left_click": "Left click", "mouse_right_click": "Right click", "mouse_middle_click": "Middle click",
	"mouse_speed_up": "Mouse faster", "mouse_speed_down": "Mouse slower",
	"joy_up": "Joystick ↑", "joy_down": "Joystick ↓", "joy_left": "Joystick ←", "joy_right": "Joystick →",
	"joy_button1": "Joystick 1", "joy_button2": "Joystick 2", "joy_button3": "Joystick 3", "joy_button4": "Joystick 4",
	"joy_hat_up": "Hat ↑", "joy_hat_down": "Hat ↓", "joy_hat_left": "Hat ←", "joy_hat_right": "Hat →",
	"joy_2_up": "Joystick 2 ↑", "joy_2_down": "Joystick 2 ↓", "joy_2_left": "Joystick 2 ←", "joy_2_right": "Joystick 2 →",
	"menu": "Menu", "wheel": "Wheel",
	"hold_port1": "Hold port 1", "hold_port2": "Hold port 2", "hold_port3": "Hold port 3", "hold_port4": "Hold port 4",
}

// actionShown is how an action shows in a binding with no label.
func actionShown(action string) string {
	a := strings.ToLower(action)
	if n, ok := actionNames[a]; ok {
		return n
	}
	if strings.HasPrefix(a, "kp") && len(a) == 3 {
		return "Keypad " + a[2:]
	}
	return strings.ToUpper(a)
}
