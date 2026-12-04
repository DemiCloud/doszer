// Package imports lists the Windows functions an executable imports.
package imports

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Import is one imported symbol (regular or delay).
type Import struct {
	DLL     string `json:"dll" yaml:"dll" toml:"dll"`
	Name    string `json:"name,omitempty" yaml:"name,omitempty" toml:"name,omitempty"`
	Ordinal int    `json:"ordinal,omitempty" yaml:"ordinal,omitempty" toml:"ordinal,omitempty"`
	HasOrd  bool   `json:"-" yaml:"-" toml:"-"`
	Delay   bool   `json:"delay,omitempty" yaml:"delay,omitempty" toml:"delay,omitempty"`
}

// File is what the headers of one executable say.
type File struct {
	Format           string   `json:"format" yaml:"format" toml:"format"` // "pe" or "ne"
	Machine          string   `json:"machine,omitempty" yaml:"machine,omitempty" toml:"machine,omitempty"`
	Subsystem        string   `json:"subsystem,omitempty" yaml:"subsystem,omitempty" toml:"subsystem,omitempty"`
	SubsystemVersion string   `json:"subsystem_version,omitempty" yaml:"subsystem_version,omitempty" toml:"subsystem_version,omitempty"`
	Imports          []Import `json:"imports,omitempty" yaml:"imports,omitempty" toml:"imports,omitempty"`
}

type section struct {
	va     uint32
	vsize  uint32
	raw    uint32
	rawPtr uint32
}

// maxImports caps the symbols read from one table, so a hostile file
// whose descriptors share one huge thunk table can not run away.
const maxImports = 1 << 16

// ErrNotPE means the data is not a Windows program (a DOS program, say).
var ErrNotPE = errors.New("not a Windows program")

var errTooMany = errors.New("too many imports")

var peSig = []byte{0x50, 0x45, 0x00, 0x00}

// isNE reports whether data is a 16-bit NE executable: an MZ header whose
// e_lfanew points at an "NE" signature.
func isNE(data []byte) bool {
	if len(data) < 0x42 || data[0] != 'M' || data[1] != 'Z' {
		return false
	}
	off := int(binary.LittleEndian.Uint32(data[0x3C:0x40]))
	if off+2 > len(data) {
		return false
	}
	return data[off] == 'N' && data[off+1] == 'E'
}

// censusPE parses one PE32 file from data and returns its report.
// header is what parsePE and parseExports need of a PE32 file's headers.
type header struct {
	machine, majorSub, minorSub, subsystem uint16
	numRva, ddOff                          int // data directory count and offset
	secs                                   []section
}

// readHeader reads a PE32 file's headers; ErrNotPE if it isn't a PE file.
func readHeader(data []byte) (*header, error) {
	le := binary.LittleEndian
	if len(data) < 0x40 || string(data[0:2]) != "MZ" {
		return nil, ErrNotPE
	}
	peOff := int(le.Uint32(data[0x3C:0x40]))
	if peOff+24 > len(data) || !bytes.Equal(data[peOff:peOff+4], peSig) {
		return nil, ErrNotPE
	}
	coff := peOff + 4
	nsec := int(le.Uint16(data[coff+2 : coff+4]))
	optSize := int(le.Uint16(data[coff+16 : coff+18]))
	optOff := coff + 20
	if optOff+96 > len(data) {
		return nil, errors.New("truncated optional header")
	}
	if le.Uint16(data[optOff:optOff+2]) != 0x10b {
		return nil, fmt.Errorf("not a PE32 file (magic %#x)", le.Uint16(data[optOff:optOff+2]))
	}
	h := &header{
		machine:   le.Uint16(data[coff : coff+2]),
		majorSub:  le.Uint16(data[optOff+48 : optOff+50]),
		minorSub:  le.Uint16(data[optOff+50 : optOff+52]),
		subsystem: le.Uint16(data[optOff+68 : optOff+70]),
		numRva:    int(le.Uint32(data[optOff+92 : optOff+96])),
		ddOff:     optOff + 96,
	}
	secOff := optOff + optSize
	for i := 0; i < nsec; i++ {
		o := secOff + i*40
		if o+40 > len(data) {
			return nil, errors.New("truncated section headers")
		}
		h.secs = append(h.secs, section{
			va:     le.Uint32(data[o+12 : o+16]),
			vsize:  le.Uint32(data[o+8 : o+12]),
			raw:    le.Uint32(data[o+16 : o+20]),
			rawPtr: le.Uint32(data[o+20 : o+24]),
		})
	}
	return h, nil
}

func parsePE(data []byte) (*File, error) {
	h, err := readHeader(data)
	if err != nil {
		return nil, err
	}
	secs, numRva, ddOff := h.secs, h.numRva, h.ddOff
	var imports []Import
	if numRva > 1 {
		impVA, impSize := dataDir(data, ddOff, 1)
		if impVA != 0 {
			impOff, err := rvaToOff(impVA, secs, data)
			if err != nil {
				return nil, fmt.Errorf("import directory: %v", err)
			}
			imps, err := parseImportTable(data, secs, impOff, int(impSize), false)
			if err != nil {
				return nil, fmt.Errorf("import directory: %v", err)
			}
			imports = append(imports, imps...)
		}
	}
	if numRva > 13 {
		dVA, dSize := dataDir(data, ddOff, 13)
		if dVA != 0 {
			dOff, err := rvaToOff(dVA, secs, data)
			if err != nil {
				return nil, fmt.Errorf("delay-import directory: %v", err)
			}
			imps, err := parseDelayTable(data, secs, dOff, int(dSize))
			if err != nil {
				return nil, fmt.Errorf("delay-import directory: %v", err)
			}
			imports = append(imports, imps...)
		}
	}

	return &File{
		Format:           "pe",
		Machine:          machineName(h.machine),
		Subsystem:        subsystemName(h.subsystem),
		SubsystemVersion: fmt.Sprintf("%d.%d", h.majorSub, h.minorSub),
		Imports:          imports,
	}, nil
}

func dataDir(data []byte, ddOff, idx int) (uint32, uint32) {
	le := binary.LittleEndian
	o := ddOff + 8*idx
	if o+8 > len(data) {
		return 0, 0
	}
	return le.Uint32(data[o : o+4]), le.Uint32(data[o+4 : o+8])
}

func rvaToOff(rva uint32, secs []section, data []byte) (int, error) {
	for _, s := range secs {
		end := s.va + uint32(max(int(s.vsize), int(s.raw)))
		if rva >= s.va && rva < end {
			o := int(s.rawPtr) + int(rva-s.va)
			if o >= len(data) {
				return 0, fmt.Errorf("rva 0x%x maps outside file", rva)
			}
			return o, nil
		}
	}
	return 0, fmt.Errorf("rva 0x%x not in any section", rva)
}

func cstr(data []byte, off int) (string, error) {
	if off < 0 || off >= len(data) {
		return "", errors.New("string offset out of range")
	}
	for i := off; i < len(data); i++ {
		if data[i] == 0 {
			return string(data[off:i]), nil
		}
	}
	return "", errors.New("unterminated string")
}

// parseImportTable walks IMAGE_IMPORT_DESCRIPTOR entries and their thunk
// tables. The ordinal flag is bit 31 of a 32-bit thunk.
func parseImportTable(data []byte, secs []section, off, size int, delay bool) ([]Import, error) {
	le := binary.LittleEndian
	var out []Import
	end := off + size
	for o := off; o+20 <= end; o += 20 {
		if o+20 > len(data) {
			return nil, errors.New("truncated import descriptor")
		}
		oft := le.Uint32(data[o : o+4])
		nameRVA := le.Uint32(data[o+12 : o+16])
		ft := le.Uint32(data[o+16 : o+20])
		if oft == 0 && nameRVA == 0 && ft == 0 {
			break
		}
		if nameRVA == 0 {
			continue
		}
		dll, err := nameAt(data, secs, nameRVA)
		if err != nil {
			return nil, err
		}
		thunkRVA := oft
		if thunkRVA == 0 {
			thunkRVA = ft
		}
		if thunkRVA == 0 {
			continue
		}
		imps, err := parseThunkTable(data, secs, thunkRVA, dll, delay)
		if err != nil {
			return nil, err
		}
		out = append(out, imps...)
	}
	return out, nil
}

// parseDelayTable walks IMAGE_DELAYDESCR entries (40 bytes each).
func parseDelayTable(data []byte, secs []section, off, size int) ([]Import, error) {
	le := binary.LittleEndian
	var out []Import
	end := off + size
	for o := off; o+40 <= end; o += 40 {
		if o+40 > len(data) {
			return nil, errors.New("truncated delay descriptor")
		}
		nameRVA := le.Uint32(data[o+4 : o+8])
		thunkRVA := le.Uint32(data[o+24 : o+28])
		if nameRVA == 0 && thunkRVA == 0 {
			break
		}
		if nameRVA == 0 {
			continue
		}
		dll, err := nameAt(data, secs, nameRVA)
		if err != nil {
			return nil, err
		}
		if thunkRVA == 0 {
			continue
		}
		imps, err := parseThunkTable(data, secs, thunkRVA, dll, true)
		if err != nil {
			return nil, err
		}
		out = append(out, imps...)
	}
	return out, nil
}

func nameAt(data []byte, secs []section, rva uint32) (string, error) {
	o, err := rvaToOff(rva, secs, data)
	if err != nil {
		return "", err
	}
	return cstr(data, o)
}

func parseThunkTable(data []byte, secs []section, rva uint32, dll string, delay bool) ([]Import, error) {
	le := binary.LittleEndian
	o, err := rvaToOff(rva, secs, data)
	if err != nil {
		return nil, err
	}
	dll = strings.ToUpper(dll)
	var out []Import
	for {
		if o+4 > len(data) {
			return nil, errors.New("truncated thunk table")
		}
		v := le.Uint32(data[o : o+4])
		if v == 0 {
			break
		}
		if len(out) >= maxImports {
			return nil, errTooMany
		}
		if v&0x80000000 != 0 {
			out = append(out, Import{DLL: dll, Ordinal: int(v & 0x7FFFFFFF), HasOrd: true, Delay: delay})
		} else {
			// IMAGE_IMPORT_BY_NAME: 2-byte Hint, then the name.
			bo, err := rvaToOff(v, secs, data)
			if err != nil {
				return nil, err
			}
			if bo+2 >= len(data) {
				return nil, errors.New("truncated import-by-name")
			}
			name, err := cstr(data, bo+2)
			if err != nil {
				return nil, err
			}
			out = append(out, Import{DLL: dll, Name: name, Delay: delay})
		}
		o += 4
	}
	return out, nil
}

func machineName(m uint16) string {
	switch m {
	case 0x14c:
		return "i386"
	case 0x8664:
		return "x86-64"
	case 0xaa64:
		return "arm64"
	case 0x1c0:
		return "ia64"
	case 0x200:
		return "powerpc"
	case 0x1c:
		return "mips"
	default:
		return fmt.Sprintf("0x%x", m)
	}
}

func subsystemName(s uint16) string {
	switch s {
	case 1:
		return "native"
	case 2:
		return "gui"
	case 3:
		return "console"
	case 5:
		return "posix-cui"
	case 7:
		return "posix-gui"
	default:
		return fmt.Sprintf("%d", s)
	}
}

// Parse reads an executable's headers: a PE32 file in full, a 16-bit NE
// file as Format "ne" with no imports. Anything else is an error.
func Parse(data []byte) (*File, error) {
	if isNE(data) {
		return &File{Format: "ne"}, nil
	}
	return parsePE(data)
}
