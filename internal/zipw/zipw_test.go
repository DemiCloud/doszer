package zipw

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"hash/crc32"
	"strings"
	"testing"
	"time"
)

func TestWriterDeterministicHeaders(t *testing.T) {
	var buf bytes.Buffer
	w := New(&buf)

	custom := time.Date(1994, 3, 15, 12, 30, 0, 0, time.UTC)
	if err := w.Add("A.TXT", strings.NewReader("hello"), false, custom); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := w.Add("B.OGG", strings.NewReader("ogg data"), true, time.Time{}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}

	if len(r.File) != 2 {
		t.Fatalf("got %d entries, want 2", len(r.File))
	}

	byName := map[string]*zip.File{}
	for _, f := range r.File {
		byName[f.Name] = f
		if f.ExternalAttrs != 0 {
			t.Errorf("%s: ExternalAttrs = %d, want 0", f.Name, f.ExternalAttrs)
		}
		if len(f.Extra) != 0 {
			t.Errorf("%s: Extra = %v, want none", f.Name, f.Extra)
		}
	}

	// A custom modification time round-trips through DOS encoding exactly
	// (2-second resolution).
	if got := byName["A.TXT"].Modified.UTC().Format("2006-01-02T15:04:05"); got != "1994-03-15T12:30:00" {
		t.Errorf("A.TXT: Modified = %s, want 1994-03-15T12:30:00", got)
	}
	// The zero time.Time clamps to the DOS epoch.
	if got := byName["B.OGG"].Modified.UTC().Format("2006-01-02T15:04:05"); got != "1980-01-01T00:00:00" {
		t.Errorf("B.OGG: Modified = %s, want 1980-01-01T00:00:00 (clamped)", got)
	}

	if byName["A.TXT"].Method != zip.Deflate {
		t.Error("A.TXT should be Deflate")
	}
	if byName["B.OGG"].Method != zip.Store {
		t.Error("B.OGG should be Store")
	}
}

func TestToDOSTimeClampsOutOfRangeYears(t *testing.T) {
	tooEarly := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	date, timeField := toDOSTime(tooEarly)
	wantDate, wantTime := toDOSTime(dosEpoch)
	if date != wantDate || timeField != wantTime {
		t.Errorf("toDOSTime(1970) = (%d,%d), want the epoch's (%d,%d)", date, timeField, wantDate, wantTime)
	}

	tooLate := time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)
	date, _ = toDOSTime(tooLate)
	if year := 1980 + int(date>>9); year != dosMaxYear {
		t.Errorf("toDOSTime(3000) year = %d, want %d", year, dosMaxYear)
	}
}

// AddRaw checks what it copies through: a corrupt entry once repacked
// "successfully" into another corrupt archive.
func TestAddRawChecksContent(t *testing.T) {
	content := []byte(strings.Repeat("doszer raw pass-through ", 200))
	var deflated bytes.Buffer
	fw, _ := flate.NewWriter(&deflated, flate.BestCompression)
	fw.Write(content)
	fw.Close()
	good := deflated.Bytes()
	broken := bytes.Clone(good)
	for i := 2; i < len(broken); i++ {
		broken[i] = 0xff
	}
	sum := crc32.ChecksumIEEE(content)
	n := uint64(len(content))
	tests := []struct {
		name    string
		method  uint16
		crc     uint32
		size    uint64
		body    []byte
		wantErr string
	}{
		{"deflate ok", zip.Deflate, sum, n, good, ""},
		{"store ok", zip.Store, sum, n, content, ""},
		{"deflate wrong CRC", zip.Deflate, sum ^ 1, n, good, "checksum error"},
		{"store wrong CRC", zip.Store, sum ^ 1, n, content, "checksum error"},
		{"deflate wrong size", zip.Deflate, sum, n + 1, good, "want"},
		{"deflate broken stream", zip.Deflate, sum, n, broken, "corrupt compressed data"},
		{"unknown method", 99, sum, n, good, "not Store or Deflate"},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		w := New(&buf)
		err := w.AddRaw("A.BIN", tt.method, tt.crc, uint64(len(tt.body)), tt.size, bytes.NewReader(tt.body), time.Time{})
		switch {
		case tt.wantErr == "" && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.wantErr)
		}
	}
}
