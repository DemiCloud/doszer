package dump

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
)

// An ImageDisk (.imd) image, Dave Dunfield's format: an ASCII header
// ("IMD 1.18: date time"), a comment ended by 0x1A, then a record per
// track: mode (0-2 FM, 3-5 MFM), cylinder, head (bit 7: a sector
// cylinder map follows, bit 6: a sector head map), sector count, sector
// size code (128<<n; 0xFF: a table of sizes), the sector numbering map,
// the optional maps, then a data record per sector: 0 unavailable, 1
// data, 2 compressed (one byte filling the sector); 3-4 the same with a
// deleted-data mark, 5-6 with a data error, 7-8 both.

// imdDisk is an ImageDisk image converted to raw sectors.
type imdDisk struct {
	Data    []byte  // the sectors in order: cylinder, head, sector
	Comment string  // the header line and comment
	Bad     []int64 // sectors not imaged (unavailable), left as zeros
	Errors  []int64 // sectors imaged with a data error, kept as read
	Deleted []int64 // sectors with a deleted-data mark
}

// imdTrack is one track record.
type imdTrack struct {
	cyl, head int
	ids       []int
	types     []byte
	data      [][]byte
}

// maxIMDSize bounds a converted image: a floppy, 2.88 MB, with room for
// extra cylinders.
const maxIMDSize = 4 << 20

// maxIMDSectors bounds a track's sectors: a 2.88 MB disk has 36.
const maxIMDSectors = 63

// decodeIMD converts an ImageDisk image of a PC disk (MFM, 512-byte
// sectors numbered alike on every track) to raw sectors, the layout of
// a .img. A disk that isn't one - FM, other sector sizes, sectors
// missing from or added to a track's numbering, as copy protection
// does - is refused: no .img holds it. Trailing cylinders with no
// sectors (unformatted, read past the disk's end) are dropped.
func decodeIMD(r io.Reader) (*imdDisk, error) {
	br := bufio.NewReader(r)
	head, err := br.ReadBytes(0x1A)
	if err != nil || !bytes.HasPrefix(head, []byte("IMD ")) {
		return nil, errors.New("not an ImageDisk image")
	}
	disk := &imdDisk{Comment: string(bytes.TrimRight(head[:len(head)-1], "\r\n"))}
	var tracks []imdTrack
	var total int64 // bytes of sectors decoded, checked as they come
	for {
		t, err := readIMDTrack(br)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("track %d: %w", len(tracks), err)
		}
		if total += int64(len(t.ids)) * sectorSize; total > maxIMDSize {
			return nil, fmt.Errorf("more than %d bytes of sectors: no floppy disk", maxIMDSize)
		}
		tracks = append(tracks, *t)
	}
	cyls, heads, spt, base := 0, 0, 0, -1
	for _, t := range tracks {
		if len(t.ids) == 0 {
			continue
		}
		cyls, heads = max(cyls, t.cyl+1), max(heads, t.head+1)
		if spt == 0 {
			spt = len(t.ids)
		} else if len(t.ids) != spt {
			return nil, fmt.Errorf("cylinder %d head %d has %d sectors, others %d: copy protected or not a PC disk", t.cyl, t.head, len(t.ids), spt)
		}
		for _, id := range t.ids {
			if base < 0 || id < base {
				base = id
			}
		}
	}
	if spt == 0 {
		return nil, errors.New("no sectors")
	}
	size := int64(cyls) * int64(heads) * int64(spt) * sectorSize
	if size > maxIMDSize {
		return nil, fmt.Errorf("%d cylinders, %d heads, %d sectors: no floppy disk", cyls, heads, spt)
	}
	disk.Data = make([]byte, size)
	seen := make([]bool, cyls*heads)
	for _, t := range tracks {
		if len(t.ids) == 0 {
			continue
		}
		tr := t.cyl*heads + t.head
		if seen[tr] {
			return nil, fmt.Errorf("cylinder %d head %d imaged twice", t.cyl, t.head)
		}
		seen[tr] = true
		used := make([]bool, spt)
		for i, id := range t.ids {
			n := id - base
			if n >= spt || used[n] {
				return nil, fmt.Errorf("cylinder %d head %d: sector numbers aren't %d-%d: copy protected or not a PC disk", t.cyl, t.head, base, base+spt-1)
			}
			used[n] = true
			lba := int64(tr*spt + n)
			copy(disk.Data[lba*sectorSize:], t.data[i])
			switch typ := t.types[i]; {
			case typ == 0:
				disk.Bad = append(disk.Bad, lba)
			case typ >= 5:
				disk.Errors = append(disk.Errors, lba)
			}
			if typ := t.types[i]; typ == 3 || typ == 4 || typ == 7 || typ == 8 {
				disk.Deleted = append(disk.Deleted, lba)
			}
		}
	}
	for tr, ok := range seen {
		if !ok {
			for n := range spt {
				disk.Bad = append(disk.Bad, int64(tr*spt+n))
			}
		}
	}
	for _, s := range [][]int64{disk.Bad, disk.Errors, disk.Deleted} {
		sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	}
	return disk, nil
}

// readIMDTrack reads one track record; io.EOF at the image's end.
func readIMDTrack(br *bufio.Reader) (*imdTrack, error) {
	var h [5]byte
	if _, err := io.ReadFull(br, h[:1]); err != nil {
		return nil, err // io.EOF: no more tracks
	}
	if _, err := io.ReadFull(br, h[1:]); err != nil {
		return nil, truncated(err)
	}
	mode, n, code := h[0], int(h[3]), h[4]
	t := &imdTrack{cyl: int(h[1]), head: int(h[2] & 0x3F)}
	switch {
	case mode > 5:
		return nil, fmt.Errorf("mode %d unknown", mode)
	case t.head > 1:
		return nil, fmt.Errorf("head %d", t.head)
	}
	maps := n
	if h[2]&0x80 != 0 {
		maps += n
	}
	if h[2]&0x40 != 0 {
		maps += n
	}
	m := make([]byte, maps)
	if _, err := io.ReadFull(br, m); err != nil {
		return nil, truncated(err)
	}
	if n == 0 {
		return t, nil
	}
	switch {
	case mode < 3:
		return nil, errors.New("FM recording: not a PC disk")
	case code != 2:
		return nil, fmt.Errorf("sectors of %s bytes, not 512: not a PC disk", sectorBytes(code))
	case n > maxIMDSectors:
		return nil, fmt.Errorf("%d sectors on a track: no floppy disk", n)
	}
	for i := range n {
		t.ids = append(t.ids, int(m[i]))
		typ, err := br.ReadByte()
		if err != nil {
			return nil, truncated(err)
		}
		var data []byte
		switch {
		case typ == 0:
		case typ > 8:
			return nil, fmt.Errorf("sector record type %d unknown", typ)
		case typ%2 == 1: // 1, 3, 5, 7: the sector's bytes
			data = make([]byte, sectorSize)
			if _, err := io.ReadFull(br, data); err != nil {
				return nil, truncated(err)
			}
		default: // 2, 4, 6, 8: one byte, repeated
			b, err := br.ReadByte()
			if err != nil {
				return nil, truncated(err)
			}
			data = bytes.Repeat([]byte{b}, sectorSize)
		}
		t.types, t.data = append(t.types, typ), append(t.data, data)
	}
	return t, nil
}

// sectorBytes names a sector size code's size.
func sectorBytes(code byte) string {
	if code == 0xFF {
		return "varying sizes"
	}
	if code > 6 {
		return fmt.Sprintf("code %d", code)
	}
	return fmt.Sprint(128 << code)
}

func truncated(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
