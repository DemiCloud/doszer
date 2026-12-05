package install

import "github.com/DemiCloud/doszer/internal/platform"

// What a game's runtime provides, as ROM folders sort games: Windows 3.x
// or Windows 9x when the runtime says so, else neither (SystemDOS: no
// runtime, or one that provides no Windows, e.g. a custom shell).
const (
	SystemDOS   = "dos"
	SystemWin3x = "windows3x"
	SystemWin9x = "windows9x"
)

// Systems are every system, in order.
var Systems = []string{SystemDOS, SystemWin3x, SystemWin9x}

// SystemOf is the system a game's runtime provides from how it boots:
// shell or os naming the shell or OS image from the system directory
// (boot.shell, boot.os), neither for no runtime. A runtime is Windows only
// when its runtime manifest or its name says so (GuessOS).
func SystemOf(shell, os string) string { return SystemOfIn("", shell, os) }

// SystemOfIn is SystemOf that reads what the shell or image declares it
// provides (its runtime manifest) from systemDir, when it is there.
func SystemOfIn(systemDir, shell, os string) string {
	name, isShell := shell, true
	if shell == "" {
		name, isShell = os, false
	}
	if name == "" {
		return SystemDOS
	}
	switch provided(systemDir, name, isShell).Platform {
	case platform.Win32:
		return SystemWin9x
	case platform.Win16:
		return SystemWin3x
	}
	return SystemDOS
}

// provided is what the named shell or image provides: declared if it is
// in systemDir with a runtime manifest, else guessed from its name
// (GuessOS).
func provided(systemDir, name string, shell bool) platform.Target {
	for _, f := range SystemFiles(systemDir) {
		if f.Name == name && f.Shell == shell {
			return f.Provided()
		}
	}
	return GuessOS(SystemFile{Name: name, Shell: shell})
}
