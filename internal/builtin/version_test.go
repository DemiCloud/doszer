package builtin

import "testing"

func TestPrograms(t *testing.T) {
	for _, p := range Programs() {
		if p.Name == "" || p.URL == "" {
			t.Errorf("program %+v: missing name or URL", p)
		}
	}
}
