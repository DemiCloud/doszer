package install

import "github.com/DemiCloud/doszer/internal/platform"

// What a game runs on, as ROM folders sort games: DOS, Windows 3.x or
// Windows 9x (config's layout, export's targets).
const (
	SystemDOS   = "dos"
	SystemWin3x = "windows3x"
	SystemWin9x = "windows9x"
)

// Systems are every system, in order.
var Systems = []string{SystemDOS, SystemWin3x, SystemWin9x}

// SystemOf is the system a game runs on from how it boots: shell or os
// naming the shell or OS image from the system directory (boot.shell,
// boot.os), neither for DOS. A shell is Windows 3.x unless its name says
// 9x; an OS image Windows 9x unless its name says 3.x (GuessOS).
func SystemOf(shell, os string) string {
	switch {
	case shell != "":
		if GuessOS(SystemFile{Name: shell, Shell: true}).Platform == platform.Win32 {
			return SystemWin9x
		}
		return SystemWin3x
	case os != "":
		if GuessOS(SystemFile{Name: os}).Platform == platform.Win16 {
			return SystemWin3x
		}
		return SystemWin9x
	}
	return SystemDOS
}
