package start

import (
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/manifest"
)

// A shell that provides Windows 9x takes the OS image's script: long
// names quoted, the display switch, the registry file.
func TestBatchWin9xShell(t *testing.T) {
	tests := []struct {
		name    string
		model   manifest.Model
		win9x   bool
		want    []string
		wantErr bool
	}{
		{"shell, 9x", manifest.ModelShell, true, []string{`START /W REGEDIT /S "D:\Program Files\INSTALL.REG"`, "QUICKRES_RUNDLLENTRY 640x480x8", `CD "\Program Files\Game"`, "START /W game.exe"}, false},
		{"shell, win31", manifest.ModelShell, false, nil, true},
		{"image", manifest.ModelOS, false, []string{"START /W game.exe"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Batch(tt.model, tt.win9x, "Program Files/Game/game.exe", "Program Files/INSTALL.REG", "640x480x8", false)
			if tt.model == manifest.ModelShell && tt.win9x {
				if !strings.Contains(got, "PATH C:\\\r\n") || strings.Contains(got, "\r\nD:\r\n") {
					t.Errorf("Cork shell wants PATH C:\\ and no D: line, got:\n%s", got)
				}
			}
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
		})
	}
}
