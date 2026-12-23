package builtin

import (
	"testing"
	"testing/fstest"
)

func TestProgramsIn(t *testing.T) {
	for _, tc := range []struct {
		name    string
		goos    string
		files   []string
		missing map[string]bool
	}{
		{"linux core only", "linux", []string{"dosbox_pure_libretro.so"}, map[string]bool{"redumper": true}},
		{"linux nothing", "linux", nil, map[string]bool{"DOSBox Pure": true, "redumper": true}},
		{"windows", "windows", []string{"dosbox_pure_libretro.dll", "redumper.exe"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fstest.MapFS{}
			for _, n := range tc.files {
				f[n] = &fstest.MapFile{Data: []byte("x")}
			}
			for _, c := range ProgramsIn(tc.goos, f) {
				if c.Missing != tc.missing[c.Name] && c.Name != "RunExit" && c.Name != "PRESSKEY" && c.Name != "WAITEXE" {
					t.Errorf("%s: Missing = %v, want %v", c.Name, c.Missing, tc.missing[c.Name])
				}
			}
		})
	}
}
