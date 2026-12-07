package manifest

import "testing"

func TestSettingsWithYML(t *testing.T) {
	yml := MachineFromYML([]byte("cpu_type: generic_pentium\r\nmem_size: 262144\r\nbogus: 1\r\nmem_xms: maybe\r\n"))
	if len(yml) != 2 {
		t.Fatalf("MachineFromYML = %v", yml)
	}
	own := Machine{"mem_size": int64(32768)}
	got := map[string]MachineSetting{}
	for _, s := range own.SettingsWith(yml) {
		got[s.Label] = s
	}
	for label, want := range map[string]MachineSetting{
		"CPU Type": {"CPU Type", "Pentium", "DOS.YML"},
		"Memory":   {"Memory", "32 MB", "Manual"},
		"XMS":      {"XMS", "On", "Default"},
	} {
		if got[label] != want {
			t.Errorf("%s = %v, want %v", label, got[label], want)
		}
	}
}
