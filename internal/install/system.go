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
func SystemOf(shell, os string) string { return SystemOfIn("", shell, os) }

// SystemOfIn is SystemOf that reads what the shell or image declares it
// provides (its runtime manifest) from systemDir, when it is there.
func SystemOfIn(systemDir, shell, os string) string {
	switch {
	case shell != "":
		if provided(systemDir, shell, true).Platform == platform.Win32 {
			return SystemWin9x
		}
		return SystemWin3x
	case os != "":
		if provided(systemDir, os, false).Platform == platform.Win16 {
			return SystemWin3x
		}
		return SystemWin9x
	}
	return SystemDOS
}

// provided is what the named shell or image provides: declared if it is
// in systemDir with a runtime manifest, else guessed from its name. A
// shell not known to be anything is Windows 3.x (GuessOS).
func provided(systemDir, name string, shell bool) platform.Target {
	for _, f := range SystemFiles(systemDir) {
		if f.Name == name && f.Shell == shell {
			return f.Provided()
		}
	}
	return GuessOS(SystemFile{Name: name, Shell: shell})
}
