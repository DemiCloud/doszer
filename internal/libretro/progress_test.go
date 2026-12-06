package libretro

import (
	"strings"
	"testing"
)

func TestCoreProgress(t *testing.T) {
	progressReset()
	curFrame.Store(7)
	for _, tc := range []struct{ msg, want string }{
		{"[DOSBOX LOG] something\n", ""},
		{"[DOSBOX STATUS] Program: PUREMENU - Cycles: -1 - Frameskip: -1 - Paused: 0\n", "program PUREMENU at frame 7"},
		{"[DOSBOX STATUS] Program: DOSBOX - Cycles: -1\n", "program DOSBOX at frame 7"},
		{"[DOSBOX STATUS] Program: DOSBOX - Cycles: 3000\n", ""}, // same program again
		{"[DOSBOX STATUS] Program: PUREMENU - Cycles: -1\n", "core booted again at frame 7"},
		{"[DOSBOX STATUS] Program: PUREMENU - Cycles: 3000\n", ""},
	} {
		if got := coreProgress(tc.msg); !strings.HasPrefix(got, tc.want) || (tc.want == "") != (got == "") {
			t.Errorf("%q: got %q, want %q", tc.msg, got, tc.want)
		}
	}
	if s := coreStamp(); !strings.HasPrefix(s, "+") || !strings.Contains(s, "s f7 ") {
		t.Errorf("stamp %q", s)
	}
}
