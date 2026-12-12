package corkinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMeta(t *testing.T) {
	setup, level := []byte("setup-bytes\n"), []byte("level one\n")
	tests := []struct {
		name, extra, title, start string
	}{
		{name: "none"},
		{name: "both", extra: "\n[meta]\ntitle = \"Example Game\"\nstart = \"Game/setup.exe\"\n", title: "Example Game", start: "Game/setup.exe"},
		{name: "start only", extra: "\n[meta]\nstart = \"Game/setup.exe\"\n", start: "Game/setup.exe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			man := writeManifest(t, "sha256:"+sum(nil), tt.extra, setup, level)
			title, start, err := Meta(man)
			if err != nil {
				t.Fatal(err)
			}
			if title != tt.title || start != tt.start {
				t.Errorf("Meta = %q, %q; want %q, %q", title, start, tt.title, tt.start)
			}
		})
	}
	if _, _, err := Meta(filepath.Join(t.TempDir(), "missing.toml")); err == nil {
		t.Error("missing manifest: no error")
	}
}

// make --cork runs replay, init, start and build as one command, from a
// manifest and a disc image to an archive.
func TestMakeCork(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the doszer binary")
	}
	setup, level := []byte("setup-bytes\n"), []byte("level one\n")
	disc := testISO(t, "EXAMPLE", setup, level)
	man := writeManifest(t, identityOf(t, disc), "\n[meta]\ntitle = \"Example Game\"\nstart = \"Game/setup.exe\"\n", setup, level)

	tmp := t.TempDir()
	exe := filepath.Join(tmp, "doszer")
	if out, err := exec.Command("go", "build", "-o", exe, "github.com/DemiCloud/doszer/cmd/doszer").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out := filepath.Join(tmp, "Example.dosz")
	cmd := exec.Command(exe, "make", "--cork", man, "--from", disc, "Example Game", out)
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+filepath.Join(tmp, "config"), "HOME="+tmp)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make --cork: %v\n%s", err, b)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("archive: %v", err)
	}
}
