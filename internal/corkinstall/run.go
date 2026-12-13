// Package corkinstall replays a Cork install manifest against a user's own
// discs: it checks each disc's media identity, then has cork-install verify
// every file and the output hash before anything is written, and writes the
// resulting tree (INSTALL.REG included) into a new folder.
package corkinstall

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	cork "github.com/DemiCloud/cork-install"
	"github.com/DemiCloud/cork-install/manifest"

	"github.com/DemiCloud/doszer/internal/iso9660"
	"github.com/DemiCloud/doszer/internal/platform"
)

// DirsFile is the file at the output's root that lists the manifest's
// [[dir]] directories, one slash-separated path a line.
const DirsFile = "CORK.DIR"

// Options say what to replay and where to.
type Options struct {
	Manifest     string            // path of the Cork manifest (TOML)
	Discs        []string          // ISO 9660 images, disc 1 first
	Out          string            // folder to create; must not exist
	Components   []string          // nil: the manifest's defaults
	Placeholders map[string]string // Cork placeholders (--set name=value)

	// NextDisc, when set, supplies the image of disc n (1-based) that the
	// manifest needs and Discs lacks, e.g. by asking the user. An empty
	// answer or an error stops the run.
	NextDisc func(n int) (string, error)
}

// Report is what a replay wrote.
type Report struct {
	Files     int
	Hash      string // sha256:<hex> over the output tree
	Reg       bool   // INSTALL.REG was written
	Warnings  []string
	Shortcuts []manifest.Shortcut
	Meta      map[string]any
}

// Run replays o.Manifest against o.Discs into o.Out. On any failure
// nothing is left at o.Out.
func Run(o Options) (rep *Report, err error) {
	f, err := os.Open(o.Manifest)
	if err != nil {
		return nil, err
	}
	m, err := manifest.Parse(f)
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", o.Manifest, err)
	}
	return replay(m, o)
}

// replay replays the parsed manifest m as Run does.
func replay(m *manifest.Manifest, o Options) (rep *Report, err error) {
	need := 0
	for _, md := range m.Media {
		need = max(need, md.Disc)
	}
	for _, fl := range m.File {
		need = max(need, fl.Media)
	}
	discs := append([]string(nil), o.Discs...)
	for len(discs) < need && o.NextDisc != nil {
		p, err := o.NextDisc(len(discs) + 1)
		if err != nil {
			return nil, fmt.Errorf("disc %d: %w", len(discs)+1, err)
		}
		if p == "" {
			break
		}
		discs = append(discs, p)
	}
	if len(discs) < need {
		return nil, fmt.Errorf("the manifest needs %d disc(s), %d given", need, len(discs))
	}

	fsys := make([]fs.FS, len(discs))
	for i, p := range discs {
		img, closeFn, err := openISO(p)
		if err != nil {
			return nil, fmt.Errorf("disc %d: %w", i+1, err)
		}
		defer closeFn()
		for _, md := range m.Media {
			if md.Disc == i+1 && md.Identity != "" {
				if err := img.CheckIdentity(md.Identity); err != nil {
					return nil, fmt.Errorf("disc %d (%s): %w", i+1, p, err)
				}
			}
		}
		fsys[i] = isoFS{img}
	}
	return replayFS(m, fsys, o)
}

// replayFS replays m over the discs' contents into o.Out through a staging
// folder beside it.
func replayFS(m *manifest.Manifest, fsys []fs.FS, o Options) (rep *Report, err error) {
	if _, err := os.Lstat(o.Out); err == nil {
		return nil, fmt.Errorf("%s: already exists", o.Out)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(o.Out), ".doszer-install-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(stage)
		}
	}()

	res, err := cork.Replay(m, cork.Options{
		Discs:        fsys,
		Components:   o.Components,
		Placeholders: o.Placeholders,
	}, dirWriter{stage})
	if err != nil {
		return nil, err
	}
	for _, d := range res.Dirs {
		if err = os.MkdirAll(filepath.Join(stage, filepath.FromSlash(d)), 0o755); err != nil {
			return nil, err
		}
	}
	// An archive keeps no empty directory (spec §8.2): list them for the
	// start script, which has the guest create them.
	if len(res.Dirs) > 0 {
		list := strings.Join(res.Dirs, "\n") + "\n"
		if err = os.WriteFile(filepath.Join(stage, DirsFile), []byte(list), 0o644); err != nil {
			return nil, err
		}
	}
	if err = os.Rename(stage, o.Out); err != nil {
		return nil, err
	}
	return &Report{
		Files:     len(res.Files),
		Hash:      res.Hash,
		Reg:       res.Reg != nil,
		Warnings:  res.Warnings,
		Shortcuts: res.Shortcuts,
		Meta:      res.Meta,
	}, nil
}

// Meta reads a Cork manifest's [meta] title and start (either may be
// empty): the name and start program doszer fills its manifest with.
func Meta(path string) (title, start string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	m, err := manifest.Parse(f)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", path, err)
	}
	title, _ = m.Meta["title"].(string)
	start, _ = m.Meta["start"].(string)
	return title, start, nil
}

// KeepsDisc reports whether a Cork manifest's [meta] disc is true: the game
// checks for its disc, so the build keeps the images beside the files.
func KeepsDisc(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	m, err := manifest.Parse(f)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	d, _ := m.Meta["disc"].(bool)
	return d, nil
}

// openISO opens a disc image: an ISO of 2048-byte sectors, or a CUE sheet
// whose first data track holds the file system.
func openISO(path string) (*iso9660.Image, func() error, error) {
	img, f, err := platform.OpenImage(path)
	if err != nil {
		return nil, nil, err
	}
	return img, f.Close, nil
}

// dirWriter writes cork-install's output tree below root.
type dirWriter struct{ root string }

func (w dirWriter) WriteFile(p string, r io.Reader) error {
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return fmt.Errorf("%s: path leaves the output folder", p)
	}
	dst := filepath.Join(w.root, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Component is a choice the manifest offers.
type Component struct {
	Name    string
	Default bool
}

// Placeholder is a value the manifest asks for.
type Placeholder struct {
	Name, Description, Default string
}

// Describe reads path's title, components and placeholders (sorted by
// name), to ask for them.
func Describe(path string) (title string, comps []Component, phs []Placeholder, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil, nil, err
	}
	defer f.Close()
	m, err := manifest.Parse(f)
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	title, _ = m.Meta["title"].(string)
	for _, c := range m.Component {
		comps = append(comps, Component{c.Name, c.Default})
	}
	for n, p := range m.Placeholder {
		phs = append(phs, Placeholder{n, p.Description, p.Default})
	}
	sort.Slice(phs, func(i, j int) bool { return phs[i].Name < phs[j].Name })
	return title, comps, phs, nil
}
