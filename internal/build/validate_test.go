package build

import (
	"testing"

	"github.com/DemiCloud/doszer/internal/manifest"
)

func TestValidateArchiveContent(t *testing.T) {
	tests := []struct {
		name    string
		model   manifest.Model
		paths   []string
		wantErr bool
	}{
		{"shell with WIN.INI", manifest.ModelShell, []string{"WINDOWS/WIN.INI"}, true},
		{"shell with a GRP file", manifest.ModelShell, []string{"WINDOWS/PROGRAM.GRP"}, true},
		{"shell without forbidden files", manifest.ModelShell, []string{"WINDOWS/WIN.COM"}, false},
		{"plain with WIN.INI is fine", manifest.ModelPlain, []string{"WINDOWS/WIN.INI"}, false},
		{"shell with DOSBOX.BAT", manifest.ModelShell, []string{"DOSBOX.BAT"}, true},
		{"OS image with DOSBOX.BAT", manifest.ModelOS, []string{"DOSBOX.BAT"}, true},
		{"plain with DOSBOX.BAT is fine", manifest.ModelPlain, []string{"DOSBOX.BAT"}, false},
		{"nested DOSBOX.BAT is fine", manifest.ModelShell, []string{"SUB/DOSBOX.BAT"}, false},
		{"paths differing in case", manifest.ModelPlain, []string{"A.TXT", "a.txt"}, true},
		{"a file and a folder of one name", manifest.ModelPlain, []string{"GAME", "GAME/GAME.EXE"}, true},
		{"a file and a folder, in other case", manifest.ModelPlain, []string{"game", "GAME/SUB/X.DAT"}, true},
		{"a directory entry beside its files is fine", manifest.ModelPlain, []string{"GAME/", "GAME/GAME.EXE"}, false},
		{"similar names are fine", manifest.ModelPlain, []string{"GAME.EXE", "GAME/GAME.EXE", "GAMES/X"}, false},
		{"absolute and climbing names end", manifest.ModelPlain, []string{"/abs/evil3.txt", "../../../evil.txt", "GAME/../../evil5.txt"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateArchiveContent(tt.paths, tt.model)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateArchiveContent() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
