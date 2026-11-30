package verify

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"testing"
)

// §8.2 allows the ZIP64 extra field only where a size needs it: a file of
// 4 GiB or more built fine, then failed verify.
func TestCheckExtra(t *testing.T) {
	field := func(id uint16, data ...byte) []byte {
		b := binary.LittleEndian.AppendUint16(nil, id)
		b = binary.LittleEndian.AppendUint16(b, uint16(len(data)))
		return append(b, data...)
	}
	zip64 := field(0x0001, make([]byte, 16)...)
	// A small entry read back from a real ZIP, so its offset is known.
	small := func(extra []byte) *zip.File {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: "A.TXT", Extra: extra})
		w.Write([]byte("x"))
		zw.Close()
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		return zr.File[0]
	}
	tests := []struct {
		name    string
		f       *zip.File
		wantErr bool
	}{
		{"no extra", small(nil), false},
		{"ZIP64 on a small entry", small(zip64), true},
		{"extended timestamp", small(field(0x5455, 1, 0, 0, 0, 0)), true},
		{"ZIP64 on a 5 GiB entry", &zip.File{FileHeader: zip.FileHeader{Name: "BIG.DAT", UncompressedSize64: 5 << 30, CompressedSize64: 5 << 30, Extra: zip64}}, false},
		{"timestamp on a 5 GiB entry", &zip.File{FileHeader: zip.FileHeader{Name: "BIG.DAT", UncompressedSize64: 5 << 30, Extra: append(bytes.Clone(zip64), field(0x5455, 1, 0, 0, 0, 0)...)}}, true},
		{"malformed", &zip.File{FileHeader: zip.FileHeader{Name: "BIG.DAT", UncompressedSize64: 5 << 30, Extra: []byte{1, 0, 99}}}, true},
	}
	for _, tt := range tests {
		if err := checkExtra(tt.f); (err != nil) != tt.wantErr {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}
