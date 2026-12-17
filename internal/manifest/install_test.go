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

// TestInstallWaitFor: wait_for is a bare file name and needs the OS image model.
func TestInstallWaitFor(t *testing.T) {
	tests := []struct {
		name, toml, wantErr string
	}{
		{"ok", "[boot]\nos = 'Windows 98'\n[install]\nexec = 'E:\\S.EXE'\nwait_for = 'ISSET32.EXE'", ""},
		{"plain model", "[install]\nexec = 'E:\\S.EXE'\nwait_for = 'X.EXE'", "needs [boot] os"},
		{"path", "[boot]\nos = 'Windows 98'\n[install]\nexec = 'E:\\S.EXE'\nwait_for = 'C:\\X.EXE'", "must be a file name"},
		{"space", "[boot]\nos = 'Windows 98'\n[install]\nexec = 'E:\\S.EXE'\nwait_for = 'X Y.EXE'", "must be a file name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte("format = 1\n"+tt.toml), "x")
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

// TestInstallEndOnInput: end_on_input needs an input with a mouse command.
func TestInstallEndOnInput(t *testing.T) {
	tests := []struct {
		name, toml, wantErr string
	}{
		{"ok", "[install]\nexec = 'E:\\S.EXE'\ninput = '(wait:5)(mouse:1,2)(click)'\nend_on_input = true", ""},
		{"keys only", "[install]\nexec = 'E:\\S.EXE'\ninput = '(wait:5)(ENTER)'\nend_on_input = true", "needs an input with a mouse command"},
		{"no input", "[install]\nexec = 'E:\\S.EXE'\nend_on_input = true", "needs an input with a mouse command"},
		{"unset", "[install]\nexec = 'E:\\S.EXE'\ninput = '(ENTER)'", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte("format = 1\n"+tt.toml), "x")
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

// TestInstallThen: [[install.then]] adds installers that run after exec.
func TestInstallThen(t *testing.T) {
	m, err := Parse([]byte("format = 1\n[boot]\nos = 'dosbox_pure/Windows 98'\n[install]\nexec = 'E:\\A.EXE'\n[[install.then]]\nexec = 'F:\\B.EXE'\nwait_for = 'B.MP'\n"), "g")
	if err != nil {
		t.Fatal(err)
	}
	want := []InstallStep{{Exec: `E:\A.EXE`}, {Exec: `F:\B.EXE`, WaitFor: "B.MP"}}
	if got := m.Install.Steps(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Steps = %+v, want %+v", got, want)
	}
	for _, bad := range []string{
		"[[install.then]]\nexec = ''\n",
		"[[install.then]]\nexec = 'F:\\B.EXE'\nwait_for = 'a b'\n",
		"[[install.then]]\nexec = 'F:\\B.EXE'\nbogus = 1\n",
	} {
		_, err := Parse([]byte("format = 1\n[boot]\nos = 'dosbox_pure/Windows 98'\n[install]\nexec = 'E:\\A.EXE'\n"+bad), "g")
		if err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
