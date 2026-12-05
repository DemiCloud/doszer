// Package winvertest builds executables with version resources, for tests.
package winvertest

import "encoding/binary"

// Blob is a version resource holding a VS_FIXEDFILEINFO.
func Blob(ms, ls uint32) []byte {
	b := make([]byte, 6+34+2+52) // header, "VS_VERSION_INFO", padding, info
	i := 40
	binary.LittleEndian.PutUint32(b[i:], 0xFEEF04BD)
	binary.LittleEndian.PutUint32(b[i+4:], 0x10000)
	binary.LittleEndian.PutUint32(b[i+8:], ms)
	binary.LittleEndian.PutUint32(b[i+12:], ls)
	return b
}

// PE builds a PE32 file whose .rsrc holds only type 16 > id 1 > lang 0x409.
func PE(res []byte) []byte {
	le := binary.LittleEndian
	d := make([]byte, 0x400+0x100)
	d[0], d[1] = 'M', 'Z'
	le.PutUint32(d[0x3c:], 0x40)
	copy(d[0x40:], "PE\x00\x00")
	le.PutUint16(d[0x44+2:], 1)    // sections
	le.PutUint16(d[0x40+20:], 224) // optional header size
	opt := 0x40 + 24
	le.PutUint16(d[opt:], 0x10b)
	dd := opt + 96
	le.PutUint32(d[dd+16:], 0x1000)
	le.PutUint32(d[dd+20:], 0x100)
	sec := opt + 224
	le.PutUint32(d[sec+8:], 0x100)
	le.PutUint32(d[sec+12:], 0x1000)
	le.PutUint32(d[sec+16:], 0x100)
	le.PutUint32(d[sec+20:], 0x400)
	r := d[0x400:]
	// root: 1 ID entry (16) > dir at 0x10; name dir at 0x10: id 1 > 0x28; lang dir at 0x28: id 0x409 > data entry 0x40
	le.PutUint16(r[14:], 1)
	le.PutUint32(r[16:], 16)
	le.PutUint32(r[20:], 0x80000000|0x20)
	le.PutUint16(r[0x20+14:], 1)
	le.PutUint32(r[0x20+16:], 1)
	le.PutUint32(r[0x20+20:], 0x80000000|0x40)
	le.PutUint16(r[0x40+14:], 1)
	le.PutUint32(r[0x40+16:], 0x409)
	le.PutUint32(r[0x40+20:], 0x60)
	le.PutUint32(r[0x60:], 0x1080)
	le.PutUint32(r[0x64:], uint32(len(res)))
	copy(r[0x80:], res)
	return d
}

// NE builds an NE file with a resource table holding one RT_VERSION.
func NE(res []byte) []byte {
	le := binary.LittleEndian
	d := make([]byte, 0x400)
	d[0], d[1] = 'M', 'Z'
	le.PutUint32(d[0x3c:], 0x40)
	copy(d[0x40:], "NE")
	le.PutUint16(d[0x40+0x24:], 0x40) // resource table, from the NE header
	le.PutUint16(d[0x40+0x26:], 0x50) // resident names table
	t := 0x80
	le.PutUint16(d[t:], 4) // shift: 16-byte units
	le.PutUint16(d[t+2:], 0x8010)
	le.PutUint16(d[t+4:], 1)
	le.PutUint16(d[t+10:], 0x20) // offset 0x200
	le.PutUint16(d[t+12:], uint16((len(res)+15)/16))
	copy(d[0x200:], res)
	return d
}
