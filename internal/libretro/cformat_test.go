package libretro

import (
	"math"
	"runtime"
	"testing"
	"unsafe"
)

func TestCFormat(t *testing.T) {
	s := []byte("abc\x00")
	ptr := uintptr(unsafe.Pointer(&s[0]))
	neg := -5
	tests := []struct {
		format string
		args   []uintptr
		want   string
	}{
		{"plain %%", nil, "plain %"},
		{"%s", []uintptr{ptr}, "abc"},
		{"%d:%u", []uintptr{uintptr(neg), 7}, "-5:7"},
		{"%08x", []uintptr{0xbeef}, "0000beef"},
		{"%lld", []uintptr{uintptr(neg)}, "-5"},
		{"%ux%u", []uintptr{640, 480}, "640x480"},
		{"%s %d", []uintptr{ptr}, "abc ?"},
		{"%5.1f", []uintptr{uintptr(math.Float64bits(2.25))}, "  2.2"},
	}
	for _, tt := range tests {
		got := cFormat(tt.format, tt.args)
		if tt.format == "%5.1f" && runtime.GOOS != "windows" {
			tt.want = "?"
		}
		if got != tt.want {
			t.Errorf("cFormat(%q) = %q, want %q", tt.format, got, tt.want)
		}
	}
}
