package imports

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

// maxExe is the largest file read for its headers.
const maxExe = 256 << 20

// Exe is one executable in an archive.
type Exe struct {
	Path string `json:"path" yaml:"path" toml:"path"`
	File
}

// Func is one imported function.
type Func struct {
	Name    string `json:"name,omitempty" yaml:"name,omitempty" toml:"name,omitempty"`
	Ordinal int    `json:"ordinal,omitempty" yaml:"ordinal,omitempty" toml:"ordinal,omitempty"`
	Delay   bool   `json:"delay,omitempty" yaml:"delay,omitempty" toml:"delay,omitempty"`
	Used    int    `json:"used_by" yaml:"used_by" toml:"used_by"` // how many of the archive's programs import it
}

// DLL is one library and the functions the archive takes from it.
type DLL struct {
	Name    string `json:"name" yaml:"name" toml:"name"`
	Bundled bool   `json:"bundled,omitempty" yaml:"bundled,omitempty" toml:"bundled,omitempty"` // the archive carries a file of that name
	Funcs   []Func `json:"funcs" yaml:"funcs" toml:"funcs"`
}

// Report is what an archive's programs import.
type Report struct {
	Exes []Exe    `json:"exes" yaml:"exes" toml:"exes"`
	DLLs []DLL    `json:"dlls" yaml:"dlls" toml:"dlls"`
	Skip []string `json:"skipped,omitempty" yaml:"skipped,omitempty" toml:"skipped,omitempty"` // programs that could not be read, with why
}

var exeExt = map[string]bool{".exe": true, ".dll": true, ".ocx": true, ".drv": true, ".scr": true, ".cpl": true, ".vxd": true}

// Scan reads every executable in the archive at zipPath and totals what
// they import, by library and function. A file that cannot be parsed is
// listed in Skip, not fatal.
func Scan(zipPath string) (*Report, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	rep := &Report{}
	have := map[string]bool{} // base names of the archive's own files, lower case
	for _, f := range zr.File {
		have[strings.ToLower(path.Base(f.Name))] = true
	}
	type key struct {
		dll, name string
		ord       int
		delay     bool
	}
	uses := map[key]map[string]bool{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !exeExt[strings.ToLower(path.Ext(f.Name))] {
			continue
		}
		if f.UncompressedSize64 > maxExe {
			rep.Skip = append(rep.Skip, f.Name+": too large")
			continue
		}
		rc, err := f.Open()
		if err != nil {
			rep.Skip = append(rep.Skip, fmt.Sprintf("%s: %v", f.Name, err))
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxExe))
		rc.Close()
		if err != nil {
			rep.Skip = append(rep.Skip, fmt.Sprintf("%s: %v", f.Name, err))
			continue
		}
		pf, err := Parse(data)
		if errors.Is(err, ErrNotPE) {
			continue
		}
		if err != nil {
			rep.Skip = append(rep.Skip, fmt.Sprintf("%s: %v", f.Name, err))
			continue
		}
		rep.Exes = append(rep.Exes, Exe{Path: f.Name, File: *pf})
		for _, im := range pf.Imports {
			k := key{im.DLL, im.Name, im.Ordinal, im.Delay}
			if uses[k] == nil {
				uses[k] = map[string]bool{}
			}
			uses[k][f.Name] = true
		}
	}
	sort.Slice(rep.Exes, func(i, j int) bool { return rep.Exes[i].Path < rep.Exes[j].Path })
	byDLL := map[string]*DLL{}
	for k, u := range uses {
		d := byDLL[k.dll]
		if d == nil {
			d = &DLL{Name: k.dll, Bundled: have[strings.ToLower(k.dll)]}
			byDLL[k.dll] = d
		}
		d.Funcs = append(d.Funcs, Func{Name: k.name, Ordinal: k.ord, Delay: k.delay, Used: len(u)})
	}
	for _, d := range byDLL {
		sort.Slice(d.Funcs, func(i, j int) bool {
			a, b := d.Funcs[i], d.Funcs[j]
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return a.Ordinal < b.Ordinal
		})
		rep.DLLs = append(rep.DLLs, *d)
	}
	sort.Slice(rep.DLLs, func(i, j int) bool { return rep.DLLs[i].Name < rep.DLLs[j].Name })
	return rep, nil
}
