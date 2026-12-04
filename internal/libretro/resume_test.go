package libretro

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

func TestResume(t *testing.T) {
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	z.Write([]byte("abcd"))
	z.Close()
	tests := []struct {
		name    string
		data    []byte
		size    uintptr
		accept  bool
		want    string // error substring; empty for none
		wantGot string
	}{
		{"plain", []byte("abcd"), 4, true, "", "abcd"},
		{"gzip", gz.Bytes(), 4, true, "", "abcd"},
		{"wrong size", []byte("abc"), 4, true, "the core's state is 4", ""},
		{"refused", []byte("abcd"), 4, false, "refused", ""},
	}
	saved := core
	defer func() { core = saved }()
	for _, tt := range tests {
		var got string
		core.serializeSize = func() uintptr { return tt.size }
		core.unserialize = func(p unsafe.Pointer, n uintptr) bool {
			got = string(unsafe.Slice((*byte)(p), n))
			return tt.accept
		}
		p := filepath.Join(t.TempDir(), "s")
		os.WriteFile(p, tt.data, 0o644)
		err := resume(p)
		if (err == nil) != (tt.want == "") || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
		if tt.want == "" && got != tt.wantGot {
			t.Errorf("%s: core got %q, want %q", tt.name, got, tt.wantGot)
		}
	}
}
