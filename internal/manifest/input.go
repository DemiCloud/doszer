package manifest

import "github.com/DemiCloud/doszer/internal/inputscript"

// checkInput checks a [boot] input string (§5.3): characters and
// commands DOSBox Pure's run_input carries out, none it would stop at.
func checkInput(s string) error { return inputscript.Check(s, false) }

// checkInstallInput checks an [install] input string: §5.3's, and the
// mouse commands of §5.14.
func checkInstallInput(s string) error { return inputscript.Check(s, true) }

// CheckInput checks a [boot] input string (§5.3).
func CheckInput(s string) error { return checkInput(s) }

// InstallInput parses an [install] input string (§5.14).
func InstallInput(s string) ([]inputscript.Step, error) { return inputscript.Parse(s, true) }
