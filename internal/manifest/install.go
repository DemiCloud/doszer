package manifest

import (
	"fmt"

	"github.com/DemiCloud/doszer/internal/inputscript"
	"regexp"
	"strings"
	"time"
)

// Install limits (spec §5.14).
const (
	DefaultInstallTimeout = 600  // seconds
	MaxInstallTimeout     = 3600 // seconds
)

// Install is [install] (spec §5.14): how to run the game's installer
// unattended, and the hash its result must have.
type Install struct {
	// Step are the installers, run in order in one session
	// ([[install.step]]); at least one.
	Step       []InstallStep `toml:"step" json:"step" yaml:"step"`
	Input      string        `toml:"input,omitempty" json:"input,omitempty" yaml:"input,omitempty"`
	Timeout    int           `toml:"timeout,omitempty" json:"timeout,omitempty" yaml:"timeout,omitempty"`
	EndOnInput bool          `toml:"end_on_input,omitempty" json:"end_on_input,omitempty" yaml:"end_on_input,omitempty"`
	Dir        []string      `toml:"dir,omitempty" json:"dir,omitempty" yaml:"dir,omitempty"`
	Media      []string      `toml:"media,omitempty" json:"media,omitempty" yaml:"media,omitempty"`
	Expect     string        `toml:"expect,omitempty" json:"expect,omitempty" yaml:"expect,omitempty"`
}

// InstallStep is [[install.step]] (spec §5.14): one installer, run after
// the one before it has ended.
type InstallStep struct {
	Exec    string `toml:"exec" json:"exec" yaml:"exec"`
	WaitFor string `toml:"wait_for,omitempty" json:"wait_for,omitempty" yaml:"wait_for,omitempty"`
	// Ready is a file that exists only once this step's disc is in the
	// drive; the step starts when it does (default: Exec's program).
	Ready string `toml:"ready,omitempty" json:"ready,omitempty" yaml:"ready,omitempty"`
}

// Steps is every installer of the session, in the order it runs them.
func (in *Install) Steps() []InstallStep { return in.Step }

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Limit is how long the installation may take.
func (in *Install) Limit() time.Duration {
	if in.Timeout == 0 {
		return DefaultInstallTimeout * time.Second
	}
	return time.Duration(in.Timeout) * time.Second
}

// validate checks [install] (§11); media are the [[source.media]] ids.
func (in *Install) validate(media map[string]bool, model Model) []error {
	var errs []error
	if len(in.Step) == 0 {
		errs = append(errs, fmt.Errorf("install.step: at least one installer is required"))
	}
	for i, st := range in.Steps() {
		pre := fmt.Sprintf("install.step[%d]", i)
		if st.WaitFor != "" {
			switch {
			case model != ModelOS:
				errs = append(errs, fmt.Errorf("%s.wait_for: needs [boot] os", pre))
			case hasControl(st.WaitFor) || strings.ContainsAny(st.WaitFor, ` \/:*?`):
				errs = append(errs, fmt.Errorf("%s.wait_for: must be a file name, got %q", pre, st.WaitFor))
			}
		}
		if st.Ready != "" {
			switch {
			case i == 0:
				errs = append(errs, fmt.Errorf("%s.ready: only for a step after the first", pre))
			case hasControl(st.Ready) || strings.ContainsAny(st.Ready, " "):
				errs = append(errs, fmt.Errorf("%s.ready: must be a DOS path with no space, got %q", pre, st.Ready))
			}
		}
		switch {
		case st.Exec == "":
			errs = append(errs, fmt.Errorf("%s.exec: must be set", pre))
		case hasControl(st.Exec):
			errs = append(errs, fmt.Errorf("%s.exec: must not contain control characters, got %q", pre, st.Exec))
		}
	}
	if err := checkInstallInput(in.Input); err != nil {
		errs = append(errs, fmt.Errorf("install.input: %w", err))
	}
	if steps, err := InstallInput(in.Input); err == nil {
		for _, st := range steps {
			if st.Kind == inputscript.Disc && st.N > len(in.Media) {
				errs = append(errs, fmt.Errorf("install.input: (disc:%d) but install.media lists %d", st.N, len(in.Media)))
				break
			}
		}
	}
	if in.EndOnInput {
		if steps, err := InstallInput(in.Input); err == nil && !inputscript.HasMouse(steps) {
			errs = append(errs, fmt.Errorf("install.end_on_input: needs an input with a mouse command"))
		}
	}
	if in.Timeout < 0 || in.Timeout > MaxInstallTimeout {
		errs = append(errs, fmt.Errorf("install.timeout: must be 1 to %d seconds, got %d", MaxInstallTimeout, in.Timeout))
	}
	for _, d := range in.Dir {
		if d == "" || strings.HasPrefix(d, "/") || strings.Contains(d, `\`) || strings.Contains(d, "..") {
			errs = append(errs, fmt.Errorf("install.dir: %q must be a folder path with forward slashes, like Program Files/Game", d))
		}
	}
	seen := map[string]bool{}
	for _, id := range in.Media {
		switch {
		case !media[id]:
			errs = append(errs, fmt.Errorf("install.media: unknown media id %q", id))
		case seen[id]:
			errs = append(errs, fmt.Errorf("install.media: %q listed twice", id))
		}
		seen[id] = true
	}
	if in.Expect != "" && !sha256Hex.MatchString(in.Expect) {
		errs = append(errs, fmt.Errorf("install.expect: must be 64 lowercase hexadecimal digits (SHA-256)"))
	}
	return errs
}
