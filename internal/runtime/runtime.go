// Package runtime reads runtime manifests (specification §13): what a
// system shell or OS image provides.
package runtime

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/platform"
)

// maxManifest caps what is read of a runtime manifest.
const maxManifest = 64 << 10

// Runtime is a parsed runtime manifest.
type Runtime struct {
	Name     string   `json:"name" yaml:"name" toml:"name"`
	Provides []string `json:"provides" yaml:"provides" toml:"provides"`
	License  string   `json:"license,omitempty" yaml:"license,omitempty" toml:"license,omitempty"`
	// Version is which release this is; compared for equality only (§13.1).
	Version string `json:"version,omitempty" yaml:"version,omitempty" toml:"version,omitempty"`
	// Redistributable: the terms allow it in an archive given to others (§13.2).
	Redistributable bool `json:"redistributable,omitempty" yaml:"redistributable,omitempty" toml:"redistributable,omitempty"`
	// Machine is the settings the runtime needs, as [machine] (§13.3).
	Machine manifest.Machine `json:"machine,omitempty" yaml:"machine,omitempty" toml:"machine,omitempty"`
	// LongNames is how the runtime reads long file names (§13.4); a value
	// not defined there is carried and ignored.
	LongNames string `json:"longnames,omitempty" yaml:"longnames,omitempty" toml:"longnames,omitempty"`
	// Files are the files an archive embedded from the runtime (§13.2);
	// never in a shell's own manifest.
	Files []File `json:"files,omitempty" yaml:"files,omitempty" toml:"files,omitempty"`
}

// File is one embedded file: where it is, and what it was when embedded.
type File struct {
	Path  string `json:"path" yaml:"path" toml:"path"`
	Size  uint64 `json:"size" yaml:"size" toml:"size"`
	CRC32 string `json:"crc32" yaml:"crc32" toml:"crc32"`
}

var crcRE = regexp.MustCompile(`^[0-9a-f]{8}$`)

// CorkNames is the LongNames value for Cork's name map (§13.4).
const CorkNames = "cork-1"

// Label is the runtime as shown: its name and, if it has one, its version.
func (r *Runtime) Label() string {
	if r.Version == "" {
		return r.Name
	}
	return r.Name + " " + r.Version
}

var tagRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// standard maps the defined tags (§13) to what a program needs. Win32
// versions are PE subsystem versions.
var standard = map[string]platform.Target{
	"win31": {Platform: platform.Win16, Major: 3, Minor: 10},
	"win95": {Platform: platform.Win32, Major: 4, Minor: 0},
	"win98": {Platform: platform.Win32, Major: 4, Minor: 10},
	"winme": {Platform: platform.Win32, Major: 4, Minor: 90},
}

// Parse reads a runtime manifest, reporting every error together.
func Parse(data []byte) (*Runtime, error) {
	var r Runtime
	if err := toml.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("runtime manifest: %w", err)
	}
	var errs []error
	if strings.TrimSpace(r.Name) == "" {
		errs = append(errs, errors.New("name is required"))
	}
	if len(r.Provides) == 0 {
		errs = append(errs, errors.New("provides needs at least one tag"))
	}
	seen := map[string]bool{}
	for _, t := range r.Provides {
		switch {
		case !tagRE.MatchString(t):
			errs = append(errs, fmt.Errorf("provides: %q is not a tag (lower case letters, digits, . _ -)", t))
		case seen[t]:
			errs = append(errs, fmt.Errorf("provides: %q twice", t))
		}
		seen[t] = true
	}
	for _, f := range r.Files {
		if err := manifest.CheckPath(f.Path); err != nil {
			errs = append(errs, fmt.Errorf("files: %w", err))
		} else if !crcRE.MatchString(f.CRC32) {
			errs = append(errs, fmt.Errorf("files: %s: crc32 is not eight lower case hexadecimal digits", f.Path))
		}
	}
	if err := r.Machine.Validate(); err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("runtime manifest: %w", err)
	}
	return &r, nil
}

// Meets reports whether the runtime runs a program that needs need: DOS
// and non-programs need nothing; a Windows program needs the oldest
// defined tag that runs it, which the runtime provides or a later tag of
// the same platform implies (§13).
func (r *Runtime) Meets(need platform.Target) bool {
	if need.Platform == platform.DOS || need.Platform == platform.NotProgram {
		return true
	}
	for _, t := range r.Provides {
		if s, ok := standard[t]; ok && s.Platform == need.Platform && !s.Less(need) {
			return true
		}
	}
	return false
}

// Highest is the newest Windows target the runtime provides, for showing
// and for sorting into a system folder; a zero Target if it provides none.
func (r *Runtime) Highest() platform.Target {
	var best platform.Target
	for _, t := range r.Provides {
		if s, ok := standard[t]; ok && (best.Platform == platform.NotProgram || best.Less(s)) {
			best = s
		}
	}
	return best
}

// Win9x reports whether the runtime provides Windows 9x (a Win32 tag),
// however it does it: a shell that stands in for the OS image takes the
// start script an image does (long names, display switch, registry).
func (r *Runtime) Win9x() bool {
	return r != nil && r.Highest().Platform == platform.Win32
}

// ReadShell reads RUNTIME.TOML from the root of the shell archive at
// path. nil, nil when there is none.
func ReadShell(path string) (*Runtime, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "RUNTIME.TOML") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, maxManifest+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxManifest {
			return nil, errors.New("runtime manifest: too large")
		}
		return Parse(data)
	}
	return nil, nil
}

// ReadImage reads the runtime manifest beside the OS image at path
// ("Windows 98.vhd": "Windows 98.runtime.toml", any case). nil, nil when
// there is none.
func ReadImage(path string) (*Runtime, error) {
	dir := filepath.Dir(path)
	want := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ".runtime.toml"
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(e.Name(), want) {
			f, err := os.Open(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			defer f.Close()
			data, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
			if err != nil {
				return nil, err
			}
			if len(data) > maxManifest {
				return nil, errors.New("runtime manifest: too large")
			}
			return Parse(data)
		}
	}
	return nil, nil
}

// Read reads the runtime manifest of the shell or OS image at path.
func Read(path string, shell bool) (*Runtime, error) {
	if shell {
		return ReadShell(path)
	}
	return ReadImage(path)
}

// Sidecar is the path of the runtime manifest beside the OS image at path.
func Sidecar(image string) string {
	return strings.TrimSuffix(image, filepath.Ext(image)) + ".runtime.toml"
}

// Text is the manifest for a runtime called name providing tags, as
// RUNTIME.TOML or a sidecar holds it, with version when it is not empty;
// the tags are checked as Parse does.
func Text(name string, tags []string, version string) ([]byte, error) {
	quoted := make([]string, len(tags))
	for i, t := range tags {
		quoted[i] = fmt.Sprintf("%q", t)
	}
	data := []byte(fmt.Sprintf("name = %q\nprovides = [%s]\n", name, strings.Join(quoted, ", ")))
	if version != "" {
		data = append(data, fmt.Sprintf("version = %q\n", version)...)
	}
	if _, err := Parse(data); err != nil {
		return nil, err
	}
	return data, nil
}
