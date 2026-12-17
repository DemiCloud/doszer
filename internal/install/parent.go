package install

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/chain"
	"github.com/DemiCloud/doszer/internal/manifest"
)

// FindParent is the built archive boot.parent names, for an installation
// that runs over it (spec §5.14): flag if given, else the first file
// called boot.parent under dirs. "" when the manifest has no parent.
func FindParent(m *manifest.Manifest, flag string, dirs []string) (string, error) {
	name := m.Boot.Parent
	if name == "" {
		if flag != "" {
			return "", errors.New("--parent: the manifest has no boot.parent")
		}
		return "", nil
	}
	path := flag
	if path == "" {
		for _, d := range dirs {
			filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
				if err != nil || path != "" {
					return filepath.SkipDir
				}
				if !e.IsDir() && strings.EqualFold(e.Name(), name) {
					path = p
					return filepath.SkipAll
				}
				return nil
			})
			if path != "" {
				break
			}
		}
		if path == "" {
			return "", fmt.Errorf("parent %s not found in the ROM folders: build it first, or pass --parent", name)
		}
	}
	for _, l := range chain.Resolve(path).Links {
		if l.Err != "" {
			return "", fmt.Errorf("parent %s: %s: %s", name, l.Name, l.Err)
		}
		if !l.Found {
			return "", fmt.Errorf("parent %s: %s not found", name, l.Name)
		}
	}
	return path, nil
}

// stageParent puts the parent's chain in dir, where DOSBox Pure resolves
// parent markers, the parent under name (the marker's). It returns the
// registry files the chain holds, as paths in its content.
func stageParent(dir, parent, name string) ([]string, error) {
	var regs []string
	for i, l := range chain.Resolve(parent).Links {
		dst := l.Name
		if i == 0 {
			dst = name
		}
		if err := linkOrCopy(l.Path, filepath.Join(dir, dst)); err != nil {
			return nil, err
		}
		r, err := registryFiles(l.Path)
		if err != nil {
			return nil, err
		}
		regs = append(regs, r...)
	}
	sort.Strings(regs)
	return regs, nil
}

func registryFiles(archive string) ([]string, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var out []string
	for _, f := range zr.File {
		base := f.Name[strings.LastIndex(f.Name, "/")+1:]
		if strings.EqualFold(base, RegistryFile) {
			out = append(out, f.Name)
		}
	}
	return out, nil
}

func linkOrCopy(src, dst string) error {
	if os.Link(src, dst) == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// importRegs is the batch lines that restore the parent chain's registry
// files before the first step.
func importRegs(regs []string) string {
	var b strings.Builder
	for _, r := range regs {
		b.WriteString(`START /W C:\WINDOWS\REGEDIT.EXE /S D:\` + strings.ReplaceAll(r, "/", `\`) + "\r\n")
	}
	return b.String()
}

// errParentChanged is an installer that changed the parent's own files.
var errParentChanged = errors.New("the installer changed files of the parent: an expansion that extends the base game belongs in one archive with it (spec §5.14)")
