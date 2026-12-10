package manifest

import (
	"reflect"
	"strings"
	"testing"
)

func TestInstallParse(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	tests := []struct {
		name  string
		toml  string
		want  Install
		limit int // seconds
	}{
		{"defaults", "format = 1\n[install]\nexec = 'D:\\INSTALL.EXE'", Install{Exec: `D:\INSTALL.EXE`}, 600},
		{"full", "format = 1\n[[source.media]]\nid = \"d1\"\nlabel = \"A.cue\"\ntracks = [{ type = \"data\", sha1 = \"" + strings.Repeat("01", 20) + "\" }]\n[install]\nexec = 'D:\\SETUP.EXE /Q'\ninput = \"(wait:2000)(enter)\"\ntimeout = 90\nmedia = [\"d1\"]\nexpect = \"" + hash + "\"",
			Install{Exec: `D:\SETUP.EXE /Q`, Input: "(wait:2000)(enter)", Timeout: 90, Media: []string{"d1"}, Expect: hash}, 90},
		{"max", "format = 1\n[install]\nexec = 'D:\\I.EXE'\ntimeout = 3600", Install{Exec: `D:\I.EXE`, Timeout: 3600}, 3600},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Parse([]byte(tt.toml), "g")
			if err != nil {
				t.Fatal(err)
			}
			if m.Install == nil || !reflect.DeepEqual(*m.Install, tt.want) {
				t.Fatalf("Install = %+v, want %+v", m.Install, tt.want)
			}
			if got := int(m.Install.Limit().Seconds()); got != tt.limit {
				t.Errorf("Limit = %ds, want %ds", got, tt.limit)
			}
		})
	}
}
