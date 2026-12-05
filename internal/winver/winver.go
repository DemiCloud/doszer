// Package winver reads the version a Windows executable carries in its
// version resource: KERNEL32.DLL of Windows 95/98/Me (PE) or KRNL386.EXE
// of Windows 3.x (NE). Specification §13.1.
package winver

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ErrNone means the file has no version resource.
var ErrNone = errors.New("no version resource")

const (
	rtVersion   = 16     // PE resource type
	neRTVersion = 0x8010 // NE resource type: RT_VERSION | 0x8000
	fixedSig    = 0xFEEF04BD
	maxDepth    = 3
)

var le = binary.LittleEndian

// Version returns the file version of a PE or NE executable as
// "major.minor.build" ("4.10.2222"), or all four fields when the third is
// not zero ("3.10.1.103").
func Version(data []byte) (string, error) {
	if len(data) < 0x40 || data[0] != 'M' || data[1] != 'Z' {
		return "", errors.New("not an executable")
	}
	off := int(le.Uint32(data[0x3c:]))
	if off < 0 || off+4 > len(data) {
		return "", errors.New("bad executable header")
	}
	var blob []byte
	var err error
	switch string(data[off : off+2]) {
	case "PE":
		blob, err = peResource(data, off)
	case "NE":
		blob, err = neResource(data, off)
	default:
		return "", errors.New("not a PE or NE executable")
	}
	if err != nil {
		return "", err
	}
	return fixedVersion(blob)
}

// fixedVersion finds VS_FIXEDFILEINFO in a version resource.
func fixedVersion(b []byte) (string, error) {
	for i := 0; i+16 <= len(b); i += 2 {
		if le.Uint32(b[i:]) == fixedSig {
			ms, ls := le.Uint32(b[i+8:]), le.Uint32(b[i+12:])
			maj, min, hi, lo := ms>>16, ms&0xffff, ls>>16, ls&0xffff
			if hi == 0 {
				return fmt.Sprintf("%d.%d.%d", maj, min, lo), nil
			}
			return fmt.Sprintf("%d.%d.%d.%d", maj, min, hi, lo), nil
		}
	}
	return "", ErrNone
}

type section struct{ va, size, raw, rawSize uint32 }

func peResource(data []byte, pe int) ([]byte, error) {
	if pe+24 > len(data) {
		return nil, errors.New("truncated PE header")
	}
	nsec := int(le.Uint16(data[pe+6:]))
	optSize := int(le.Uint16(data[pe+20:]))
	opt := pe + 24
	if opt+optSize > len(data) || optSize < 96 {
		return nil, errors.New("truncated PE header")
	}
	dd := opt + 96
	switch le.Uint16(data[opt:]) {
	case 0x10b:
	case 0x20b:
		dd = opt + 112
	default:
		return nil, errors.New("unknown PE format")
	}
	if dd+8*3 > opt+optSize {
		return nil, ErrNone
	}
	rva, size := le.Uint32(data[dd+16:]), le.Uint32(data[dd+20:])
	if rva == 0 || size == 0 {
		return nil, ErrNone
	}
	secOff := opt + optSize
	if nsec > 96 || secOff+nsec*40 > len(data) {
		return nil, errors.New("truncated PE section table")
	}
	secs := make([]section, nsec)
	for i := range secs {
		s := data[secOff+i*40:]
		secs[i] = section{va: le.Uint32(s[12:]), size: le.Uint32(s[8:]), rawSize: le.Uint32(s[16:]), raw: le.Uint32(s[20:])}
	}
	toOff := func(r uint32) (int, error) {
		for _, s := range secs {
			n := s.rawSize
			if s.size != 0 && s.size < n {
				n = s.size
			}
			if r >= s.va && r-s.va < n {
				o := int(s.raw) + int(r-s.va)
				if o < 0 || o >= len(data) {
					break
				}
				return o, nil
			}
		}
		return 0, errors.New("resource outside the sections")
	}
	base, err := toOff(rva)
	if err != nil {
		return nil, err
	}
	// Walk type 16 > first name > first language.
	dir := base
	for depth := 0; depth < maxDepth; depth++ {
		if dir+16 > len(data) {
			return nil, errors.New("truncated resource directory")
		}
		named, ids := int(le.Uint16(data[dir+12:])), int(le.Uint16(data[dir+14:]))
		first := dir + 16
		var ent []byte
		switch depth {
		case 0:
			e := first + named*8 // ID entries follow the named ones
			for i := 0; i < ids; i++ {
				if e+8 > len(data) {
					return nil, errors.New("truncated resource directory")
				}
				if le.Uint32(data[e:]) == rtVersion {
					ent = data[e : e+8]
					break
				}
				e += 8
			}
			if ent == nil {
				return nil, ErrNone
			}
		default:
			if named+ids == 0 || first+8 > len(data) {
				return nil, ErrNone
			}
			ent = data[first : first+8]
		}
		next := le.Uint32(ent[4:])
		if depth == maxDepth-1 {
			if next&0x80000000 != 0 {
				return nil, errors.New("bad resource tree")
			}
			e := base + int(next)
			if e < 0 || e+16 > len(data) {
				return nil, errors.New("truncated resource entry")
			}
			o, err := toOff(le.Uint32(data[e:]))
			if err != nil {
				return nil, err
			}
			n := int(le.Uint32(data[e+4:]))
			if n < 0 || n > 1<<20 || o+n > len(data) {
				return nil, errors.New("bad version resource size")
			}
			return data[o : o+n], nil
		}
		if next&0x80000000 == 0 {
			return nil, errors.New("bad resource tree")
		}
		dir = base + int(next&0x7fffffff)
	}
	return nil, ErrNone
}

func neResource(data []byte, ne int) ([]byte, error) {
	if ne+0x28 > len(data) {
		return nil, errors.New("truncated NE header")
	}
	// The table is absent when it starts where the resident names do.
	if le.Uint16(data[ne+0x24:]) == le.Uint16(data[ne+0x26:]) {
		return nil, ErrNone
	}
	rt := ne + int(le.Uint16(data[ne+0x24:]))
	if rt+2 > len(data) {
		return nil, errors.New("truncated NE resource table")
	}
	shift := uint(le.Uint16(data[rt:]))
	if shift > 15 {
		return nil, errors.New("bad NE resource alignment")
	}
	p := rt + 2
	for p+2 <= len(data) {
		typ := le.Uint16(data[p:])
		if typ == 0 {
			break
		}
		if p+8 > len(data) {
			break
		}
		count := int(le.Uint16(data[p+2:]))
		p += 8
		if typ != neRTVersion {
			p += count * 12
			continue
		}
		if count == 0 || p+12 > len(data) {
			return nil, ErrNone
		}
		o := int(le.Uint16(data[p:])) << shift
		n := int(le.Uint16(data[p+2:])) << shift
		if n > 1<<20 || o < 0 || o+n > len(data) {
			return nil, errors.New("bad version resource")
		}
		return data[o : o+n], nil
	}
	return nil, ErrNone
}
