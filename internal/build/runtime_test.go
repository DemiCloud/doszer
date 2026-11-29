package build

import (
	"strings"
	"testing"
	"time"

	"github.com/DemiCloud/doszer/internal/manifest"
)

func intPtr(i int) *int { return &i }

func TestBuildAutoboot(t *testing.T) {
	tests := []struct {
		name string
		boot manifest.Boot
		want string
	}{
		{"exec only", manifest.Boot{Exec: `C:\GAME.EXE`}, `C:\GAME.EXE`},
		{"shell", manifest.Boot{Shell: "dosbox_pure/Win31"}, "S*dosbox_pure/Win31"},
		{"os", manifest.Boot{OS: "dosbox_pure/Win98"}, "O*dosbox_pure/Win98"},
		{
			"exec, skip and disc",
			manifest.Boot{Exec: `C:\GAME.EXE`, Skip: intPtr(120), Disc: "Disc 1"},
			"C:\\GAME.EXE\r\n120\r\nDisc 1",
		},
		{
			"disc alone, no startup mode",
			manifest.Boot{Disc: "Disc 2"},
			"\r\n\r\nDisc 2",
		},
		{
			"exec and disc, no skip: middle empty line kept",
			manifest.Boot{Exec: `C:\GAME.EXE`, Disc: "Disc 1"},
			"C:\\GAME.EXE\r\n\r\nDisc 1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(BuildAutoboot(&tt.boot)); got != tt.want {
				t.Errorf("BuildAutoboot(%+v) = %q, want %q", tt.boot, got, tt.want)
			}
		})
	}
}

func TestNeedsAutoboot(t *testing.T) {
	if NeedsAutoboot(&manifest.Boot{}) {
		t.Error("empty boot should not need AUTOBOOT.DBP")
	}
	if !NeedsAutoboot(&manifest.Boot{Disc: "Disc 1"}) {
		t.Error("disc alone should need AUTOBOOT.DBP")
	}
}

func TestEffectiveManifestSetsName(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\n"), "Original Name")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	data, err := effectiveManifest(m, "Override Name")
	if err != nil {
		t.Fatalf("effectiveManifest: %v", err)
	}

	reparsed, err := manifest.Parse(data, "fallback")
	if err != nil {
		t.Fatalf("effective manifest does not re-parse: %v\n%s", err, data)
	}
	if reparsed.Name != "Override Name" {
		t.Errorf("Name = %q, want %q", reparsed.Name, "Override Name")
	}
}

func TestAddRuntimeFiles(t *testing.T) {
	fs := newFileSet()
	fs.set(manifest.FileName, dataEntry([]byte("stale"), time.Date(1994, 1, 1, 0, 0, 0, 0, time.UTC)))

	m := &manifest.Manifest{
		Format: manifest.FormatVersion,
		Name:   "Example",
		Boot:   manifest.Boot{Exec: `C:\GAME.EXE`, Parent: "Shared.shell"},
	}

	if err := addRuntimeFiles(fs, m, "Example"); err != nil {
		t.Fatalf("addRuntimeFiles: %v", err)
	}

	autoboot, ok := fs.get("AUTOBOOT.DBP")
	if !ok {
		t.Fatal("missing AUTOBOOT.DBP")
	}
	if !autoboot.modified.Equal(Epoch) {
		t.Errorf("AUTOBOOT.DBP modified = %v, want the fixed epoch %v (§8.2)", autoboot.modified, Epoch)
	}

	parent, ok := fs.get("Shared.shell.parent")
	if !ok {
		t.Fatal("missing Shared.shell.parent")
	}
	if data, _ := parent.bytes(); len(data) != 0 {
		t.Errorf("Shared.shell.parent should be zero bytes, got %d", len(data))
	}
	if !parent.modified.Equal(Epoch) {
		t.Errorf("Shared.shell.parent modified = %v, want the fixed epoch %v (§8.2)", parent.modified, Epoch)
	}

	manifestEntry, ok := fs.get(manifest.FileName)
	if !ok {
		t.Fatal("missing DOSZ.TOML")
	}
	if !manifestEntry.modified.Equal(Epoch) {
		t.Errorf("DOSZ.TOML modified = %v, want the fixed epoch %v (§8.2), not the stale source time", manifestEntry.modified, Epoch)
	}
	if data, _ := manifestEntry.bytes(); string(data) == "stale" {
		t.Error("DOSZ.TOML was not replaced by the generated runtime file")
	}
}

func TestAddRuntimeFilesInputPad(t *testing.T) {
	src := `format = 1
[[input.pad]]
b = "space Fire"
l3 = "menu"
`
	m, err := manifest.Parse([]byte(src), "Example")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		existing string // the build's DOS.YML, "" for none
		wantYML  string
	}{
		{"generated", "", "input_pad_b: space Fire\r\n"},
		{
			"merged into the build's own DOS.YML",
			"cpu_cycles: 20000\ninput_pad_a: enter Old\n",
			"cpu_cycles: 20000\r\ninput_pad_b: space Fire\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := newFileSet()
			if tt.existing != "" {
				fs.set("dos.yml", dataEntry([]byte(tt.existing), time.Date(1994, 1, 1, 0, 0, 0, 0, time.UTC)))
			}
			if err := addRuntimeFiles(fs, m, "Example"); err != nil {
				t.Fatal(err)
			}

			pad, ok := fs.get("PADMAP.DBP")
			if !ok {
				t.Fatal("missing PADMAP.DBP")
			}
			// b (ID 0) = space (53), l3 (ID 14) = menu (225).
			if data, _ := pad.bytes(); string(data) != string([]byte{0, 2, 0, 53, 14, 225}) {
				t.Errorf("PADMAP.DBP = %v", data)
			}

			yml, ok := fs.get("DOS.YML")
			if !ok {
				t.Fatal("missing DOS.YML")
			}
			if data, _ := yml.bytes(); unpad(t, data) != tt.wantYML {
				t.Errorf("DOS.YML = %q, want %q", data, tt.wantYML)
			}
			if !yml.modified.Equal(Epoch) || !pad.modified.Equal(Epoch) {
				t.Error("generated files must use the fixed epoch (§8.2)")
			}
		})
	}
}

func TestAddRuntimeFilesNoDOSYMLWithoutExpressibleBinding(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\n[[input.pad]]\nl3 = \"menu\"\n"), "Example")
	if err != nil {
		t.Fatal(err)
	}
	fs := newFileSet()
	if err := addRuntimeFiles(fs, m, "Example"); err != nil {
		t.Fatal(err)
	}
	if _, ok := fs.get("DOS.YML"); ok {
		t.Error("DOS.YML generated for a mapping it can't express")
	}
	if _, ok := fs.get("PADMAP.DBP"); !ok {
		t.Error("missing PADMAP.DBP")
	}
}

// TestMachineDOSYML: [machine] (§5.12) alone makes DOS.YML; in a build's
// own, its keys are replaced and the rest kept (§6.8.3).
func TestMachineDOSYML(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\n[machine]\ncpu_max_year = 1995\nmem_ems = false\n"), "Example")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, existing, want string
	}{
		{"alone", "", "cpu_max_year: 1995\r\nmem_ems: false\r\n"},
		{"over the build's own", "cpu_max_year: 1990\nrun_path: C:\\GAME.EXE\nsound_card: sb16\n", "run_path: C:\\GAME.EXE\r\nsound_card: sb16\r\ncpu_max_year: 1995\r\nmem_ems: false\r\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var existing []byte
			if tt.existing != "" {
				existing = []byte(tt.existing)
			}
			got := BuildDOSYML(m, existing)
			if unpad(t, got) != tt.want {
				t.Errorf("DOS.YML = %q, want %q", got, tt.want)
			}
			if again := BuildDOSYML(m, got); string(again) != string(got) {
				t.Errorf("not idempotent: %q", again)
			}
		})
	}
	if BuildDOSYML(&manifest.Manifest{Format: 1}, []byte("cycles: max\n")) != nil {
		t.Error("no [machine] and no pad: DOS.YML should be left alone")
	}
}

// TestInputDOSYML: boot.input (§5.3) is DOS.YML's run_input, first, and
// replaces the build's own.
func TestInputDOSYML(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\n[boot]\nos = \"a/Win98\"\ninput = \"(wait:1000)(enter)\"\n[machine]\nmem_ems = false\n"), "Example")
	if err != nil {
		t.Fatal(err)
	}
	got := BuildDOSYML(m, []byte("run_input: (esc)\nsound_card: sb16\n"))
	want := "sound_card: sb16\r\nrun_input: (wait:1000)(enter)\r\nmem_ems: false\r\n"
	if unpad(t, got) != want {
		t.Errorf("DOS.YML = %q, want %q", got, want)
	}
}

// unpad checks data is padded to padBlock (§6.8.3, §8.3) and returns it
// without its padding line.
func unpad(t *testing.T, data []byte) string {
	t.Helper()
	if len(data)%padBlock != 0 {
		t.Errorf("%d bytes: not padded to %d", len(data), padBlock)
	}
	s := string(data)
	if i := strings.LastIndex(strings.TrimRight(s, "\r\n"), "\n"); i >= 0 && strings.HasPrefix(s[i+1:], "#") {
		return s[:i+1]
	}
	return s
}

func TestPad(t *testing.T) {
	for _, n := range []int{0, 1, 100, padBlock - 3, padBlock - 2, padBlock - 1, padBlock, padBlock + 5} {
		data := []byte(strings.Repeat("x", n))
		got := pad(append([]byte(nil), data...), "\r\n")
		if len(got)%padBlock != 0 || string(got[:n]) != string(data) {
			t.Errorf("pad(%d bytes) = %d bytes", n, len(got))
		}
		if n%padBlock != 0 && !strings.HasSuffix(string(got), " \r\n") && !strings.HasSuffix(string(got), "#\r\n") {
			t.Errorf("pad(%d bytes): no padding line", n)
		}
	}
}
