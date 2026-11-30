package dump

import (
	"bytes"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// imdOpts changes how encodeIMD writes an image.
type imdOpts struct {
	mode       byte             // 0 for MFM 250 kbps (5)
	code       byte             // sector size code, 0 for 2 (512)
	interleave bool             // sectors listed out of order
	compress   bool             // sectors of one byte written as type 2
	types      map[int64]byte   // a sector's record type (0, 5, 3, ...)
	skip       map[[2]int]bool  // tracks left out
	ids        map[[2]int][]int // a track's sector numbers, as given
	extra      int              // empty cylinders after the disk
	empty      map[[2]int]bool  // tracks recorded with no sectors
}

// encodeIMD writes raw sectors (cyls x heads x spt) as an ImageDisk image.
func encodeIMD(raw []byte, cyls, heads, spt int, o imdOpts) []byte {
	var b bytes.Buffer
	b.WriteString("IMD 1.18: 01/04/1993 10:00:00\r\nExample Game disk 1\x1A")
	mode, code := byte(5), byte(2)
	if o.mode != 0 {
		mode = o.mode
	}
	if o.code != 0 {
		code = o.code
	}
	for c := range cyls + o.extra {
		for h := range heads {
			tr := [2]int{c, h}
			if o.skip[tr] {
				continue
			}
			if c >= cyls || o.empty[tr] {
				b.Write([]byte{mode, byte(c), byte(h), 0, code})
				continue
			}
			var order []int
			for i := range spt {
				order = append(order, i)
			}
			if o.interleave { // 2:1: even sectors, then odd
				order = order[:0]
				for _, odd := range []int{0, 1} {
					for i := odd; i < spt; i += 2 {
						order = append(order, i)
					}
				}
			}
			b.Write([]byte{mode, byte(c), byte(h), byte(spt), code})
			ids := o.ids[tr]
			for i, n := range order {
				if ids != nil {
					b.WriteByte(byte(ids[i]))
				} else {
					b.WriteByte(byte(n + 1))
				}
			}
			for _, n := range order {
				lba := int64((c*heads+h)*spt + n)
				sec := raw[lba*512 : lba*512+512]
				typ, ok := o.types[lba]
				if !ok {
					typ = 1
				}
				switch {
				case typ == 0:
					b.WriteByte(0)
				case o.compress && bytes.Count(sec, sec[:1]) == 512:
					b.Write([]byte{typ + 1, sec[0]})
				default:
					b.WriteByte(typ)
					b.Write(sec)
				}
			}
		}
	}
	return b.Bytes()
}

// TestDecodeIMD: an ImageDisk image of a PC disk converts to the raw
// sectors, compressed and interleaved ones in place; sectors not imaged
// are zeros and listed; a disk no .img holds is refused.
func TestDecodeIMD(t *testing.T) {
	const cyls, heads, spt = 4, 2, 9
	raw := make([]byte, cyls*heads*spt*512)
	for i := range raw {
		if i/512%3 != 0 { // every third sector all zeros, to compress
			raw[i] = byte(i*7 + i/512)
		}
	}
	zeroed := func(sectors ...int64) []byte {
		b := append([]byte{}, raw...)
		for _, s := range sectors {
			clear(b[s*512 : s*512+512])
		}
		return b
	}
	tests := []struct {
		name               string
		o                  imdOpts
		want               []byte // nil for an error
		bad, errs, deleted []int64
	}{
		{name: "plain", want: raw},
		{name: "compressed", o: imdOpts{compress: true}, want: raw},
		{name: "interleaved", o: imdOpts{interleave: true, compress: true}, want: raw},
		{name: "trailing empty cylinders", o: imdOpts{extra: 2}, want: raw},
		{name: "unavailable sector", o: imdOpts{types: map[int64]byte{20: 0}}, want: zeroed(20), bad: []int64{20}},
		{name: "missing track", o: imdOpts{skip: map[[2]int]bool{{1, 0}: true}}, want: zeroed(18, 19, 20, 21, 22, 23, 24, 25, 26),
			bad: []int64{18, 19, 20, 21, 22, 23, 24, 25, 26}},
		{name: "unformatted track", o: imdOpts{empty: map[[2]int]bool{{0, 1}: true}}, want: zeroed(9, 10, 11, 12, 13, 14, 15, 16, 17),
			bad: []int64{9, 10, 11, 12, 13, 14, 15, 16, 17}},
		{name: "data error, deleted mark", o: imdOpts{types: map[int64]byte{5: 5, 7: 3, 8: 7}}, want: raw,
			errs: []int64{5, 8}, deleted: []int64{7, 8}},
		{name: "FM", o: imdOpts{mode: 2}},
		{name: "1024-byte sectors", o: imdOpts{code: 3}},
		{name: "sector numbered out of range", o: imdOpts{ids: map[[2]int][]int{{2, 1}: {1, 2, 3, 4, 5, 6, 7, 8, 10}}}},
		{name: "sector numbered twice", o: imdOpts{ids: map[[2]int][]int{{2, 1}: {1, 2, 3, 4, 5, 6, 7, 8, 8}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			disk, err := decodeIMD(bytes.NewReader(encodeIMD(raw, cyls, heads, spt, tt.o)))
			if tt.want == nil {
				if err == nil {
					t.Fatal("decoded, want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(disk.Data, tt.want) {
				t.Errorf("%d bytes decoded, differ from the %d wanted", len(disk.Data), len(tt.want))
			}
			if disk.Comment != "IMD 1.18: 01/04/1993 10:00:00\r\nExample Game disk 1" {
				t.Errorf("comment %q", disk.Comment)
			}
			for _, c := range []struct {
				what      string
				got, want []int64
			}{{"bad", disk.Bad, tt.bad}, {"errors", disk.Errors, tt.errs}, {"deleted", disk.Deleted, tt.deleted}} {
				if !reflect.DeepEqual(c.got, c.want) {
					t.Errorf("%s %v, want %v", c.what, c.got, c.want)
				}
			}
		})
	}
	for _, bad := range []string{"", "IMG 1.18\x1A", "IMD 1.18: no end", "IMD 1.18\x1A\x05\x00\x00\x09"} {
		if _, err := decodeIMD(bytes.NewReader([]byte(bad))); err == nil {
			t.Errorf("%q decoded, want an error", bad)
		}
	}
}

// A decompression bomb stops as its sectors pass a floppy's size, not
// after every track is expanded: 40000 tracks of 255 compressed sectors
// once cost 5.8 GB before the size check.
func TestDecodeIMDBomb(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("IMD 1.18\x1A")
	for tr := range 4000 {
		const n = 60
		b.Write([]byte{5, byte(tr / 2), byte(tr % 2), n, 2})
		for i := range n {
			b.WriteByte(byte(i + 1))
		}
		for range n {
			b.Write([]byte{2, 0xE5})
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := decodeIMD(bytes.NewReader(b.Bytes()))
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "no floppy disk") {
		t.Errorf("err = %v", err)
	}
	if d := after.TotalAlloc - before.TotalAlloc; d > 64<<20 {
		t.Errorf("allocated %d bytes", d)
	}

	// More sectors on a track than any floppy has.
	b.Reset()
	b.WriteString("IMD 1.18\x1A")
	b.Write([]byte{5, 0, 0, 255, 2})
	b.Write(make([]byte, 255))
	if _, err := decodeIMD(bytes.NewReader(b.Bytes())); err == nil || !strings.Contains(err.Error(), "255 sectors on a track") {
		t.Errorf("255 sectors: err = %v", err)
	}
}
