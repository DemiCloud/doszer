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
	Exec       string   `toml:"exec" json:"exec" yaml:"exec"`
	Input      string   `toml:"input,omitempty" json:"input,omitempty" yaml:"input,omitempty"`
	Timeout    int      `toml:"timeout,omitempty" json:"timeout,omitempty" yaml:"timeout,omitempty"`
	WaitFor    string   `toml:"wait_for,omitempty" json:"wait_for,omitempty" yaml:"wait_for,omitempty"`
	EndOnInput bool     `toml:"end_on_input,omitempty" json:"end_on_input,omitempty" yaml:"end_on_input,omitempty"`
	Media      []string `toml:"media,omitempty" json:"media,omitempty" yaml:"media,omitempty"`
	Expect     string   `toml:"expect,omitempty" json:"expect,omitempty" yaml:"expect,omitempty"`
}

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
	if in.WaitFor != "" {
		switch {
		case model != ModelOS:
			errs = append(errs, fmt.Errorf("install.wait_for: needs [boot] os"))
		case hasControl(in.WaitFor) || strings.ContainsAny(in.WaitFor, ` \/:*?`):
			errs = append(errs, fmt.Errorf("install.wait_for: must be a file name, got %q", in.WaitFor))
		}
	}
	switch {
	case in.Exec == "":
		errs = append(errs, fmt.Errorf("install.exec: must be set"))
	case hasControl(in.Exec):
		errs = append(errs, fmt.Errorf("install.exec: must not contain control characters, got %q", in.Exec))
	}
	if err := checkInstallInput(in.Input); err != nil {
		errs = append(errs, fmt.Errorf("install.input: %w", err))
	}
	if in.EndOnInput {
		if steps, err := InstallInput(in.Input); err == nil && !inputscript.HasMouse(steps) {
			errs = append(errs, fmt.Errorf("install.end_on_input: needs an input with a mouse command"))
		}
	}
	if in.Timeout < 0 || in.Timeout > MaxInstallTimeout {
		errs = append(errs, fmt.Errorf("install.timeout: must be 1 to %d seconds, got %d", MaxInstallTimeout, in.Timeout))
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
