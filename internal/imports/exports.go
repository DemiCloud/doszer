package imports

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

// maxExports caps the entries read from an export table (ordinals are 16
// bits).
const maxExports = 1 << 16

// Exports are the functions a library exports, by name and by ordinal.
// Forwarders count: the loader follows them.
type Exports struct {
	Names    []string `json:"names,omitempty"`
	Ordinals []int    `json:"ordinals,omitempty"`
}

// ParseExports reads a PE32 file's export table. ErrNotPE for a file that
// isn't one; an empty Exports for one that exports nothing.
func ParseExports(data []byte) (*Exports, error) {
	h, err := readHeader(data)
	if err != nil {
		return nil, err
	}
	ex := &Exports{}
	if h.numRva < 1 {
		return ex, nil
	}
	va, _ := dataDir(data, h.ddOff, 0)
	if va == 0 {
		return ex, nil
	}
	le := binary.LittleEndian
	off, err := rvaToOff(va, h.secs, data)
	if err != nil {
		return nil, fmt.Errorf("export directory: %v", err)
	}
	if off+40 > len(data) {
		return nil, errors.New("export directory: truncated")
	}
	base := int(le.Uint32(data[off+16:]))
	nFuncs := int(le.Uint32(data[off+20:]))
	nNames := int(le.Uint32(data[off+24:]))
	if nFuncs > maxExports || nNames > maxExports {
		return nil, errors.New("export directory: too many entries")
	}
	table := func(rva uint32, n, size int) (int, error) {
		if n == 0 {
			return 0, nil
		}
		o, err := rvaToOff(rva, h.secs, data)
		if err != nil || o+n*size > len(data) {
			return 0, errors.New("export directory: table outside the file")
		}
		return o, nil
	}
	funcs, err := table(le.Uint32(data[off+28:]), nFuncs, 4)
	if err != nil {
		return nil, err
	}
	names, err := table(le.Uint32(data[off+32:]), nNames, 4)
	if err != nil {
		return nil, err
	}
	ords, err := table(le.Uint32(data[off+36:]), nNames, 2)
	if err != nil {
		return nil, err
	}
	used := make([]bool, nFuncs) // an entry of 0 is a gap in the ordinals
	for i := 0; i < nFuncs; i++ {
		if le.Uint32(data[funcs+4*i:]) != 0 {
			used[i] = true
			ex.Ordinals = append(ex.Ordinals, base+i)
		}
	}
	for i := 0; i < nNames; i++ {
		idx := int(le.Uint16(data[ords+2*i:]))
		if idx >= nFuncs || !used[idx] {
			continue
		}
		name, err := nameAt(data, h.secs, le.Uint32(data[names+4*i:]))
		if err != nil {
			return nil, fmt.Errorf("export name: %v", err)
		}
		ex.Names = append(ex.Names, name)
	}
	sort.Strings(ex.Names)
	return ex, nil
}

// Provided is the libraries a shell archive carries, by lower-case base
// file name, with what each exports. A library found more than once (in
// several folders) has the union of them, so a function is only reported
// missing when no copy has it. Files that aren't PE32 libraries are left
// out; one that can't be read is no error.
func Provided(zipPath string) (map[string]*Exports, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out := map[string]*Exports{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 > maxExe || !exeExt[strings.ToLower(path.Ext(f.Name))] || strings.EqualFold(path.Ext(f.Name), ".exe") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxExe))
		rc.Close()
		if err != nil {
			continue
		}
		ex, err := ParseExports(data)
		if err != nil {
			continue
		}
		k := strings.ToLower(path.Base(f.Name))
		if old := out[k]; old != nil {
			old.Names = append(old.Names, ex.Names...)
			old.Ordinals = append(old.Ordinals, ex.Ordinals...)
		} else {
			out[k] = ex
		}
	}
	return out, nil
}

// Missing is what a library the archive imports from lacks.
type Missing struct {
	DLL   string
	Funcs []string // "Name" or "#ordinal"
}

// MissingFrom lists the functions rep's programs import from libraries
// that provided carries but that don't export them. Libraries the archive
// bundles itself, libraries provided lacks (the system has them, or the
// program fails to start anyway) and delay-loaded imports (usually
// guarded) are not judged.
func MissingFrom(rep *Report, provided map[string]*Exports) []Missing {
	var out []Missing
	for _, d := range rep.DLLs {
		ex := provided[strings.ToLower(d.Name)]
		if d.Bundled || ex == nil {
			continue
		}
		names := make(map[string]bool, len(ex.Names))
		for _, n := range ex.Names {
			names[n] = true
		}
		ords := make(map[int]bool, len(ex.Ordinals))
		for _, o := range ex.Ordinals {
			ords[o] = true
		}
		m := Missing{DLL: d.Name}
		for _, f := range d.Funcs {
			switch {
			case f.Delay:
			case f.Name != "" && !names[f.Name]:
				m.Funcs = append(m.Funcs, f.Name)
			case f.Name == "" && !ords[f.Ordinal]:
				m.Funcs = append(m.Funcs, fmt.Sprintf("#%d", f.Ordinal))
			}
		}
		if len(m.Funcs) > 0 {
			out = append(out, m)
		}
	}
	return out
}
