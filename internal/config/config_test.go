package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// isolate sandboxes Load from the real environment: an empty working
// directory and an empty XDG_CONFIG_HOME, so tests never read the actual
// user's config files.
func isolate(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDefault(t *testing.T) {
	if got := Default().Build.OggQuality; got != 6 {
		t.Errorf("OggQuality = %d, want 6", got)
	}
}

func TestLoadNoFilesReturnsDefaults(t *testing.T) {
	isolate(t)

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Errorf("cfg = %+v, want defaults %+v", cfg, Default())
	}
}

func TestLoadUserConfigLayer(t *testing.T) {
	isolate(t)

	userPath, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, userPath, "[build]\nogg_quality = 8")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Build.OggQuality != 8 {
		t.Errorf("OggQuality = %d, want 8", cfg.Build.OggQuality)
	}
}

// A config.toml in the working directory is some other program's: not
// read, not even checked.
func TestLoadIgnoresWorkingDirectory(t *testing.T) {
	isolate(t)

	userPath, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, userPath, "[build]\nogg_quality = 8")
	writeFile(t, FileName, "[site]\ntitle = 'not doszer'")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Build.OggQuality != 8 {
		t.Errorf("OggQuality = %d, want the user config's 8", cfg.Build.OggQuality)
	}
}

func TestLoadSourceOverridesUserConfig(t *testing.T) {
	isolate(t)

	userPath, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, userPath, "[build]\nogg_quality = 3")

	source := t.TempDir()
	writeFile(t, filepath.Join(source, "DOSZ.TOML"), `
format = 1

[x-doszer.build]
ogg_quality = 9
`)

	cfg, err := Load(source)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Build.OggQuality != 9 {
		t.Errorf("OggQuality = %d, want 9", cfg.Build.OggQuality)
	}
}

func TestLoadIgnoresOrdinaryManifestKeys(t *testing.T) {
	isolate(t)

	source := t.TempDir()
	writeFile(t, filepath.Join(source, "DOSZ.TOML"), `
format = 1
name   = "Example Game"

[boot]
exec = 'C:\GAME.EXE'

[[file]]
path = "A.BAT"
text = "@ECHO OFF\r\n"
`)

	cfg, err := Load(source)
	if err != nil {
		t.Fatalf("Load should ignore ordinary manifest keys: %v", err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Errorf("cfg = %+v, want unchanged defaults %+v", cfg, Default())
	}
}

func TestLoadMergesTemplatesByKey(t *testing.T) {
	isolate(t)

	userPath, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, userPath, `
[install.templates]
a = "user-a"
b = "user-b"
`)
	source := t.TempDir()
	writeFile(t, filepath.Join(source, "DOSZ.TOML"), `
format = 1

[x-doszer.install.templates]
b = "src-b"
c = "src-c"
`)

	cfg, err := Load(source)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Relative template paths are relative to the file that sets them.
	userDir := filepath.Dir(userPath)
	want := map[string]string{"a": filepath.Join(userDir, "user-a"), "b": filepath.Join(source, "src-b"), "c": filepath.Join(source, "src-c")}
	if !reflect.DeepEqual(cfg.Install.Templates, want) {
		t.Errorf("Templates = %v, want %v", cfg.Install.Templates, want)
	}
}

func TestLoadRejectsUnknownKeyInOwnFile(t *testing.T) {
	isolate(t)

	userPath, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, userPath, "[build]\nogg_qualityy = 3")

	if _, err := Load(""); err == nil {
		t.Fatal("Load should reject an unknown key in config.toml")
	}
}

func TestLoadMissingSourceDirSkipsLayer(t *testing.T) {
	isolate(t)

	cfg, err := Load(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Errorf("cfg = %+v, want defaults %+v", cfg, Default())
	}
}

func TestUserConfigPathRespectsXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")

	got, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("/xdg", "doszer", "config.toml"); got != want {
		t.Errorf("UserConfigPath() = %q, want %q", got, want)
	}
}

func TestUserConfigPathFallsBackToHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/example")

	got, err := UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("/home/example", ".config", "doszer", "config.toml"); got != want {
		t.Errorf("UserConfigPath() = %q, want %q", got, want)
	}
}

func TestLoadResolvesRelativePaths(t *testing.T) {
	isolate(t)
	userPath, _ := UserConfigPath()
	abs := filepath.Join(t.TempDir(), "saves")
	writeFile(t, userPath, "[paths]\nsystem = \"system\"\nsaves = '"+abs+"'\nroms = [\"../roms\", \"more\"]\n[defaults]\nos = \"dosbox_pure/Win98\"\n")

	cfg, origins, err := LoadOrigins("")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(userPath)
	tests := []struct{ got, want string }{
		{cfg.Paths.System, filepath.Join(dir, "system")},
		{cfg.Paths.Saves, abs},
		{cfg.Paths.ROMs[0], filepath.Join(filepath.Dir(dir), "roms")},
		{cfg.Paths.ROMs[1], filepath.Join(dir, "more")},
		{cfg.Defaults.OS, "dosbox_pure/Win98"}, // a system directory path, not a host one
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
	for _, k := range []string{"paths.system", "paths.saves", "paths.roms", "defaults.os"} {
		if origins[k] != userPath {
			t.Errorf("origins[%s] = %q, want %q", k, origins[k], userPath)
		}
	}
	if _, ok := origins["build.ogg_quality"]; ok {
		t.Error("build.ogg_quality has an origin but no file sets it")
	}
}

func TestPortable(t *testing.T) {
	isolate(t)
	exeDir := t.TempDir()
	executable = func() (string, error) { return filepath.Join(exeDir, "doszer"), nil }
	t.Cleanup(func() { executable = os.Executable })

	xdg, _ := XDGConfigPath()
	writeFile(t, xdg, "[build]\nogg_quality = 2")
	if Portable() {
		t.Fatal("portable without a config.toml beside the executable")
	}
	if p, _ := UserConfigPath(); p != xdg {
		t.Fatalf("UserConfigPath = %q, want %q", p, xdg)
	}

	portable := filepath.Join(exeDir, FileName)
	writeFile(t, portable, "[build]\nogg_quality = 4")
	if !Portable() {
		t.Fatal("not portable with a config.toml beside the executable")
	}
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Build.OggQuality != 4 {
		t.Errorf("OggQuality = %d, want the portable file's 4 (XDG's ignored)", cfg.Build.OggQuality)
	}

	// Run from the executable's directory: still one layer.
	t.Chdir(exeDir)
	if l := Layers(""); len(l) != 1 || l[0].Kind != "portable" {
		t.Errorf("Layers = %+v, want the portable file only", l)
	}

	// Directories beside the executable are defaults.
	os.MkdirAll(filepath.Join(exeDir, "roms"), 0o755)
	t.Chdir(t.TempDir())
	if d := FindROMDir(); d.From != FromExe || filepath.Base(d.Path) != "roms" {
		t.Errorf("FindROMDir = %+v", d)
	}
	os.MkdirAll("roms", 0o755)
	if d := FindROMDir(); d.From != "./roms" {
		t.Errorf("FindROMDir = %+v, want ./roms first", d)
	}
}

func TestDirOf(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	cfg := Default()
	if d := ROMDirsOf(cfg, ""); d != nil {
		t.Errorf("ROMDirsOf with nothing = %+v", d)
	}
	rd := t.TempDir()
	home, _ := os.UserHomeDir()
	writeFile(t, filepath.Join(home, RetroDECKConfig), `{"paths": {"roms_path": "`+rd+`"}}`)
	if d := ROMDirsOf(cfg, ""); !reflect.DeepEqual(d, []Dir{{Path: rd, From: FromRetroDECK}}) {
		t.Errorf("ROMDirsOf = %+v, want RetroDECK's", d)
	}
	cfg.Paths.ROMs = List{"/r", "/s"}
	if d := ROMDirsOf(cfg, ""); !reflect.DeepEqual(d, []Dir{{Path: "/r", From: "paths.roms"}, {Path: "/s", From: "paths.roms"}}) {
		t.Errorf("ROMDirsOf = %+v, want paths.roms", d)
	}
	if d := ROMDirsOf(cfg, "/f"); !reflect.DeepEqual(d, []Dir{{Path: "/f", From: "--rom-dir"}}) {
		t.Errorf("ROMDirsOf = %+v, want the flag", d)
	}
}

func TestSetupUser(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if Configured() {
		t.Fatal("configured before setup")
	}
	p, err := SetupUser()
	if err != nil {
		t.Fatal(err)
	}
	if !Configured() {
		t.Fatal("not configured after setup")
	}
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := DataDir()
	if len(cfg.Paths.ROMs) != 1 || cfg.Paths.ROMs[0] != filepath.Join(data, "roms") || cfg.Paths.System != filepath.Join(data, "system") {
		t.Errorf("cfg = %+v", cfg)
	}
	if fi, err := os.Stat(cfg.Paths.Saves); err != nil || !fi.IsDir() {
		t.Errorf("save dir not made: %v", err)
	}
	if xdg, _ := XDGConfigPath(); p != xdg {
		t.Errorf("path = %s, want %s", p, xdg)
	}
}

// RetroDECK: its ROM folder with a subfolder per system, its BIOS
// folder, no paths.saves (run keeps RetroDECK's per-folder saves),
// nothing made in RetroDECK's folders; the user profile ignores it.
func TestSetupRetroDECK(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if RetroDECK().Usable() {
		t.Fatal("usable without retrodeck.json")
	}
	if _, err := SetupRetroDECK(RetroDECK()); err == nil {
		t.Fatal("set up without RetroDECK")
	}
	rd := t.TempDir()
	roms, bios := filepath.Join(rd, "roms"), filepath.Join(rd, "bios")
	os.MkdirAll(roms, 0o755)
	os.MkdirAll(bios, 0o755)
	writeFile(t, filepath.Join(home, RetroDECKConfig), `{"paths": {"roms_path": "`+roms+`", "bios_path": "`+bios+`", "saves_path": "`+filepath.Join(rd, "saves")+`"}}`)
	if !RetroDECK().Usable() {
		t.Fatal("not usable")
	}
	if _, err := SetupRetroDECK(RetroDECK()); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Paths.ROMs, List{roms}) || cfg.Paths.System != bios || cfg.Paths.Saves != "" || !cfg.Layout.Systems {
		t.Errorf("cfg = %+v", cfg)
	}
	want := []Dir{{Path: filepath.Join(roms, "dos")}, {Path: filepath.Join(roms, "windows3x")}, {Path: filepath.Join(roms, "windows9x")}}
	if got := LibraryDirs(cfg.Layout, []Dir{{Path: roms}}); !reflect.DeepEqual(got, want) {
		t.Errorf("LibraryDirs = %v, want %v", got, want)
	}
	if es, _ := os.ReadDir(rd); len(es) != 2 {
		t.Errorf("RetroDECK's folder changed: %v", es)
	}

	// A folder the user chose: its roms and bios.
	if _, err := RetroDECKFolder(home); err == nil {
		t.Error("a folder without roms and bios taken")
	}
	if d, err := RetroDECKFolder(rd); err != nil || d.ROMs != roms || d.BIOS != bios {
		t.Errorf("RetroDECKFolder = %+v, %v", d, err)
	}

	// The user profile is doszer's own folders, one folder, RetroDECK or not.
	xdg, _ := XDGConfigPath()
	os.Remove(xdg)
	if _, err := SetupUser(); err != nil {
		t.Fatal(err)
	}
	cfg, _ = Load("")
	if data, _ := DataDir(); cfg.Paths.System != filepath.Join(data, "system") || cfg.Layout.Systems {
		t.Errorf("user profile = %+v, want doszer's folders, one folder", cfg)
	}
}

func TestLayout(t *testing.T) {
	def := Default().Layout
	tests := []struct {
		name    string
		l       Layout
		system  string
		folder  string
		folders []string
	}{
		{"one folder", def, "windows9x", "", nil},
		{"per system", Layout{true, "dos", "windows3x", "windows9x"}, "windows3x", "windows3x", []string{"dos", "windows3x", "windows9x"}},
		{"shared", Layout{true, "dos", "pc", "pc"}, "windows9x", "pc", []string{"dos", "pc"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if f := tt.l.Folder(tt.system); f != tt.folder {
				t.Errorf("Folder(%s) = %q, want %q", tt.system, f, tt.folder)
			}
			if f := tt.l.Folders(); !reflect.DeepEqual(f, tt.folders) {
				t.Errorf("Folders = %v, want %v", f, tt.folders)
			}
		})
	}
}

// layout's values are checked: a bool, and folder names that stay in
// the ROM folder.
func TestLayoutValues(t *testing.T) {
	tests := []struct {
		name, file string
		ok         bool
	}{
		{"set", "[layout]\nsystems = true\ndos = 'DOS Games'\n", true},
		{"not a bool", "[layout]\nsystems = 'yes'\n", false},
		{"a path", "[layout]\ndos = '../dos'\n", false},
		{"dot dot", "[layout]\nwindows9x = '..'\n", false},
		{"empty", "[layout]\nwindows3x = ''\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), FileName)
			writeFile(t, p, tt.file)
			if _, _, err := LoadFile(p); (err == nil) != tt.ok {
				t.Errorf("err = %v, want ok %v", err, tt.ok)
			}
		})
	}
	p := filepath.Join(t.TempDir(), FileName)
	if err := Set(p, "layout.systems", "true"); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, "layout.dos", "a/b"); err == nil {
		t.Error("set a path as a folder name")
	}
	if cfg, _, err := LoadFile(p); err != nil || !cfg.Layout.Systems || cfg.Layout.DOS != "dos" {
		t.Errorf("cfg = %+v, %v", cfg.Layout, err)
	}
}

func TestSourcesDirOf(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if d := SourcesDirOf(Default()); d.Path != "" || d.From != FromTemp {
		t.Errorf("not set up: %+v, want a temporary folder", d)
	}
	exeDir := t.TempDir()
	executable = func() (string, error) { return filepath.Join(exeDir, "doszer"), nil }
	t.Cleanup(func() { executable = os.Executable })
	writeFile(t, filepath.Join(exeDir, FileName), "")
	if d := SourcesDirOf(Default()); d.Path != filepath.Join(exeDir, "sources") {
		t.Errorf("portable, no sources folder yet: %+v, want beside doszer", d)
	}
	cfg := Default()
	cfg.Paths.Sources = "/s"
	if d := SourcesDirOf(cfg); d.Path != "/s" {
		t.Errorf("set: %+v", d)
	}
}

// Portable, what doszer records goes in state/ beside the executable,
// out of the way of its config and content folders.
func TestPortableStateDir(t *testing.T) {
	isolate(t)
	exeDir := t.TempDir()
	executable = func() (string, error) { return filepath.Join(exeDir, "doszer"), nil }
	t.Cleanup(func() { executable = os.Executable })
	writeFile(t, filepath.Join(exeDir, FileName), "")
	for name, f := range map[string]func() (string, error){"state": StateDir, "playtime.json": StatsPath, "logs": LogsDir} {
		p, err := f()
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(exeDir, "state")
		if name != "state" {
			want = filepath.Join(want, name)
		}
		if p != want {
			t.Errorf("%s: %s, want %s", name, p, want)
		}
	}
}

// A config file's values are checked like their flags: ogg_quality = 99
// was accepted, paths.roms = 5 became a folder "5", and defaults.os with a
// line break flowed into init's manifest.
func TestLoadRejectsBadValues(t *testing.T) {
	tests := []struct{ name, toml, want string }{
		{"ogg_quality out of range", "[build]\nogg_quality = 99\n", "not a number from -1 to 10"},
		{"ogg_quality a string", "[build]\nogg_quality = '6'\n", "not a number from -1 to 10"},
		{"roms an integer", "[paths]\nroms = 5\n", "is not a string"},
		{"roms array with an integer", "[paths]\nroms = ['a', 5]\n", "not a folder"},
		{"system a boolean", "[paths]\nsystem = true\n", "is not a string"},
		{"defaults.os with a line break", "[defaults]\nos = \"Windows 98\\nV*evil\"\n", "control characters"},
		{"defaults.shell with an extension", "[defaults]\nshell = 'Win31.zip'\n", "extension"},
		{"defaults.os with ..", "[defaults]\nos = '../Win98'\n", `".."`},
		{"install.os entry a number", "[install.os]\nWin98 = 3\n", "is not a string"},
	}
	for _, tt := range tests {
		p := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(p, []byte(tt.toml), 0o644)
		if _, _, err := LoadFile(p); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("[build]\nogg_quality = -1\n[paths]\nroms = ['a', 'b']\n[defaults]\nos = 'dosbox_pure/Win98'\n"), 0o644)
	if _, _, err := LoadFile(p); err != nil {
		t.Errorf("valid file: %v", err)
	}
	if err := Set(p, "defaults.os", "Win98\r\nO*x"); err == nil {
		t.Error("Set accepted defaults.os with CR/LF")
	}
}
