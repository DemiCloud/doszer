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

	cork "github.com/DemiCloud/cork-install"
	"github.com/DemiCloud/cork-install/manifest"

	"github.com/DemiCloud/doszer/internal/iso9660"
)

// Options say what to replay and where to.
type Options struct {
	Manifest     string            // path of the Cork manifest (TOML)
	Discs        []string          // ISO 9660 images, disc 1 first
	Out          string            // folder to create; must not exist
	Components   []string          // nil: the manifest's defaults
	Placeholders map[string]string // Cork placeholders (--set name=value)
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

	need := 0
	for _, md := range m.Media {
		need = max(need, md.Disc)
	}
	for _, fl := range m.File {
		need = max(need, fl.Media)
	}
	if len(o.Discs) < need {
		return nil, fmt.Errorf("the manifest needs %d disc(s), %d given", need, len(o.Discs))
	}

	fsys := make([]fs.FS, len(o.Discs))
	for i, p := range o.Discs {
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

// openISO opens an image of 2048-byte sectors.
func openISO(path string) (*iso9660.Image, func() error, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	img, err := iso9660.Open(io.NewSectionReader(f, 0, st.Size()))
	if err != nil {
		f.Close()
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
