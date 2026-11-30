package main

import (
	"errors"
	"testing"
)

func TestWSLToWindows(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/mnt/d/temp/roms/Recoil.dosz", `D:\temp\roms\Recoil.dosz`},
		{"/mnt/c", `C:\`},
		{"/mnt/c/", `C:\`},
		{"/mnt/wsl/x", "/mnt/wsl/x"},
		{"/home/user/x.dosz", "/home/user/x.dosz"},
		{"Recoil.dosz", "Recoil.dosz"},
		{`D:\temp`, `D:\temp`},
	}
	for _, tt := range tests {
		if got := wslToWindows(tt.in); got != tt.want {
			t.Errorf("wslToWindows(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// Errors name the path and the reason, not the Windows API call behind
// them.
func TestErrorText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"GetFileAttributesEx ../x.dosz: The system cannot find the file specified.", "../x.dosz: The system cannot find the file specified."},
		{`a.cue: CreateFile C:\x\a.bin: Access is denied.`, `a.cue: C:\x\a.bin: Access is denied.`},
		{"stat x: no such file or directory", "stat x: no such file or directory"},
	}
	for _, tt := range tests {
		if got := errorText(errors.New(tt.in)); got != tt.want {
			t.Errorf("errorText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
