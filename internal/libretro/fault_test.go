package libretro

import (
	"strings"
	"testing"
	"unsafe"
)

func TestFaultOf(t *testing.T) {
	type record struct {
		Code  uint32
		Flags uint32
		Chain uintptr
		Addr  uintptr
		N     uint32
		_     uint32
		Info  [15]uintptr
	}
	type pointers struct {
		Rec *record
		Ctx *[0x400]byte
	}
	for _, tc := range []struct {
		name  string
		code  uint32
		want  []string
		fatal bool
	}{
		{"access violation", 0xC0000005, []string{"0xC0000005 EXCEPTION_ACCESS_VIOLATION", "at: 0x1234 (core.dll+0x10)", "region: test", "writing address 0xDEAD", "rip 00000000000000AA"}, true},
		{"C++ exception", 0xE06D7363, nil, false},
		{"breakpoint", 0x80000003, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := new([0x400]byte)
			*(*uint64)(unsafe.Pointer(&ctx[0xF8])) = 0xAA
			ep := &pointers{&record{Code: tc.code, Addr: 0x1234, N: 2, Info: [15]uintptr{1, 0xDEAD}}, ctx}
			code, report, ok := faultOf(unsafe.Pointer(ep), func(uintptr) string { return "core.dll+0x10" }, func(uintptr) string { return "region: test\n" }, []string{"line one"})
			if ok != tc.fatal || code != tc.code {
				t.Fatalf("code %#x ok %v, want %#x %v", code, ok, tc.code, tc.fatal)
			}
			for _, w := range append(tc.want, "line one") {
				if tc.fatal && !strings.Contains(report, w) {
					t.Errorf("report lacks %q:\n%s", w, report)
				}
			}
		})
	}
}
