package manifest

import "testing"

func TestMachineSettings(t *testing.T) {
	got := Machine{"mem_size": int64(65536), "sound_gus": true}.Settings()
	want := map[string]string{
		"CPU Type":          "486DX (mixed) [Auto]",
		"Memory":            "64 MB [Manual]",
		"Gravis Ultrasound": "On [Manual]",
		"Sound Card":        "SB16 [Default]",
		"3dfx Voodoo":       "Voodoo 1, 8 MB [Default]",
	}
	seen := 0
	for _, s := range got {
		if w, ok := want[s.Label]; ok {
			seen++
			if g := s.Value + " [" + s.Source + "]"; g != w {
				t.Errorf("%s = %q, want %q", s.Label, g, w)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("found %d of %d settings in %v", seen, len(want), got)
	}
}
