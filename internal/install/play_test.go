package install

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/config"
)

func TestPlay(t *testing.T) {
	systemDir, saveDir := fakeDOSBoxPure(t)
	old := launch
	var title string
	launch = func(e Env, s *Session) error {
		title = s.Title
		if s.CoreOptions["dosbox_pure_bootos_ramdisk"] != "true" || s.CoreOptions["dosbox_pure_menu_time"] != "0" {
			t.Errorf("play core options %v", s.CoreOptions)
		}
		data, err := os.ReadFile(os.Getenv("FAKE_SAVE"))
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(e.SaveDir, s.Name+os.Getenv("FAKE_SUFFIX")), data, 0o644)
	}
	t.Cleanup(func() { launch = old })
	save := filepath.Join(t.TempDir(), "fixture.pure.zip")
	os.WriteFile(save, zipBytes(t, map[string]string{"GAME/SAVE.DAT": "x"}), 0o644)
	t.Setenv("FAKE_SAVE", save)
	t.Setenv("FAKE_SUFFIX", ".pure.zip")
	writeOSImage(t, saveDir, "Win98.img", make([]byte, 64<<10))

	tests := []struct {
		name    string
		files   map[string]string
		system  string
		wantErr string
		title   string
	}{
		{"plain", map[string]string{"GAME/GAME.EXE": "MZ", "AUTOBOOT.DBP": "C:\\GAME\\GAME.EXE\n"}, "", "", "Doszer (Example Game)"},
		{"OS image", map[string]string{"GAME/GAME.EXE": "MZ", "AUTOBOOT.DBP": "O*dosbox_pure/Win98"}, systemDir, "", "Doszer (Example Game)"},
		{"manifest name", map[string]string{"DOSZ.TOML": "format = 1\nname = \"The Example Game\"\n", "GAME/GAME.EXE": "MZ"}, "", "", "Doszer (The Example Game)"},
		{"manifest that doesn't parse", map[string]string{"DOSZ.TOML": "format = [", "GAME/GAME.EXE": "MZ"}, "", "", "Doszer (Example Game)"},
		{"OS image missing", map[string]string{"AUTOBOOT.DBP": "O*dosbox_pure/Win95"}, systemDir, "not found", ""},
		{"no system directory", map[string]string{"AUTOBOOT.DBP": "O*dosbox_pure/Win98\r\n0\r\n"}, "", "system directory", ""},
	}
	t.Setenv("HOME", t.TempDir()) // no RetroDECK
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			archive := filepath.Join(t.TempDir(), "Example Game.dosz")
			os.WriteFile(archive, zipBytes(t, tt.files), 0o644)
			folder, err := SaveFolder(archive, saveDir)
			if err != nil {
				t.Fatal(err)
			}
			os.Remove(filepath.Join(folder, "Example Game.pure.zip"))
			_, err = Play(archive, tt.system, saveDir, false, nil, "")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if title != tt.title {
				t.Errorf("title %q, want %q", title, tt.title)
			}
			// The save is named after the archive, and kept in the game's
			// own folder.
			if _, err := os.Stat(filepath.Join(folder, "Example Game.pure.zip")); err != nil {
				t.Fatal(err)
			}
		})
	}

	if _, err := Play(save+".missing", "", saveDir, false, nil, ""); err == nil {
		t.Fatal("missing archive accepted")
	}
}

func TestSessionOptions(t *testing.T) {
	tests := []struct {
		name    string
		extra   map[string]string
		want    map[string]string // keys that must be set
		wantErr bool
	}{
		{"none", nil, map[string]string{"dosbox_pure_bootos_ramdisk": "true"}, false},
		{"full key", map[string]string{"dosbox_pure_cycles": "max"}, map[string]string{"dosbox_pure_cycles": "max"}, false},
		{"short key", map[string]string{"midi": "mt32"}, map[string]string{"dosbox_pure_midi": "mt32"}, false},
		{"spec option", map[string]string{"bootos_ramdisk": "diff"}, nil, true},
		{"spec option, full key", map[string]string{"dosbox_pure_menu_time": "99"}, nil, true},
	}
	for _, tt := range tests {
		got, err := sessionOptions(tt.extra)
		if (err != nil) != tt.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tt.name, err, tt.wantErr)
			continue
		}
		for k, v := range tt.want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", tt.name, k, got[k], v)
			}
		}
	}
}

func TestPlaySaveDirNoCreate(t *testing.T) {
	// RetroDECK keeps saves per ROM folder: roms/dos and roms/windows9x
	// archives, both DOSBox Pure's, save in saves/dos and saves/windows9x.
	type layout struct {
		retroDECK  bool // write retrodeck.json
		noSaves    bool // its saves_path doesn't exist
		localSaves bool // a saves/ folder in the working directory
	}
	tests := []struct {
		name    string
		layout  layout
		archive string // relative to the RetroDECK home
		want    string // relative to it; "" for none (Discover's default)
	}{
		{"no RetroDECK", layout{}, "roms/dos/Game.dosz", ""},
		{"dos folder", layout{retroDECK: true}, "roms/dos/Game.dosz", "saves/dos"},
		{"windows9x folder", layout{retroDECK: true}, "roms/windows9x/Game.dosz", "saves/windows9x"},
		{"outside the ROM folders", layout{retroDECK: true}, "builds/Game.dosz", ""},
		{"ROM folder's sibling with a shared prefix", layout{retroDECK: true}, "roms2/dos/Game.dosz", ""},
		{"saves_path missing", layout{retroDECK: true, noSaves: true}, "roms/dos/Game.dosz", ""},
		{"./saves first", layout{retroDECK: true, localSaves: true}, "roms/dos/Game.dosz", "work/saves"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			rd := filepath.Join(home, "retrodeck")
			if tt.layout.retroDECK {
				os.MkdirAll(filepath.Join(rd, "roms"), 0o755)
				if !tt.layout.noSaves {
					os.MkdirAll(filepath.Join(rd, "saves"), 0o755)
				}
				cfg := filepath.Join(home, config.RetroDECKConfig)
				os.MkdirAll(filepath.Dir(cfg), 0o755)
				os.WriteFile(cfg, []byte(`{"paths": {"roms_path": "`+filepath.Join(rd, "roms")+`", "saves_path": "`+filepath.Join(rd, "saves")+`"}}`), 0o644)
			}
			work := filepath.Join(rd, "work")
			os.MkdirAll(work, 0o755)
			if tt.layout.localSaves {
				os.MkdirAll(filepath.Join(work, "saves"), 0o755)
			}
			t.Chdir(work)
			archive := filepath.Join(rd, filepath.FromSlash(tt.archive))

			got, err := PlaySaveDirNoCreate(archive)
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if tt.want != "" {
				want = filepath.Join(rd, filepath.FromSlash(tt.want))
			}
			if got != want {
				t.Fatalf("PlaySaveDirNoCreate = %q, want %q", got, want)
			}
		})
	}
}

func TestPlayUsesRetroDECKSaves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())
	roms, saves := filepath.Join(home, "roms"), filepath.Join(home, "saves")
	os.MkdirAll(filepath.Join(roms, "dos"), 0o755)
	os.MkdirAll(saves, 0o755)
	cfg := filepath.Join(home, config.RetroDECKConfig)
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte(`{"paths": {"roms_path": "`+roms+`", "saves_path": "`+saves+`"}}`), 0o644)
	archive := filepath.Join(roms, "dos", "Example Game.dosz")
	os.WriteFile(archive, zipBytes(t, map[string]string{"GAME/GAME.EXE": "MZ"}), 0o644)

	old := launch
	var got string
	launch = func(e Env, s *Session) error { got = e.SaveDir; return nil }
	t.Cleanup(func() { launch = old })
	if _, err := Play(archive, "", "", false, nil, ""); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(saves, "dos"); got != want {
		t.Fatalf("save dir %q, want %q", got, want)
	}
	// A save directory given wins, with a folder of the game's own in it.
	given := t.TempDir()
	want, err := SaveFolder(archive, given)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Play(archive, "", given, false, nil, ""); err != nil || got != want {
		t.Fatalf("save dir %q, err %v, want %q", got, err, want)
	}
	if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
		t.Fatalf("%s not created: %v", want, err)
	}
}

func TestPlayKeepsNothingUnconfigured(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no RetroDECK
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Chdir(t.TempDir())
	archive := filepath.Join(t.TempDir(), "Example Game.dosz")
	os.WriteFile(archive, zipBytes(t, map[string]string{"GAME/GAME.EXE": "MZ"}), 0o644)

	old := launch
	var got string
	launch = func(e Env, s *Session) error {
		got = e.SaveDir
		return os.WriteFile(filepath.Join(e.SaveDir, "Example Game.pure.zip"), []byte("save"), 0o644)
	}
	t.Cleanup(func() { launch = old })

	env, err := Play(archive, "", "", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !env.Temporary {
		t.Error("not set up, yet the saves were kept")
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Errorf("temporary save dir %s still there: %v", got, err)
	}

	// Set up (a config file), the saves are kept: in doszer's cache here.
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	os.MkdirAll(filepath.Join(xdg, "doszer"), 0o755)
	os.WriteFile(filepath.Join(xdg, "doszer", "config.toml"), nil, 0o644)
	if env, err = Play(archive, "", "", false, nil, ""); err != nil {
		t.Fatal(err)
	}
	if env.Temporary || !strings.HasPrefix(got, cache) {
		t.Errorf("set up: save dir %s (temporary %v), want doszer's cache under %s", got, env.Temporary, cache)
	}
	if _, err := os.Stat(filepath.Join(got, "Example Game.pure.zip")); err != nil {
		t.Errorf("save not kept: %v", err)
	}

	// Fresh: a temporary folder, removed, whatever is configured; the
	// kept save untouched.
	kept := got
	launch = func(e Env, s *Session) error {
		got = e.SaveDir
		if _, err := os.Stat(filepath.Join(e.SaveDir, "Example Game.pure.zip")); err == nil {
			t.Error("a fresh session sees the kept save")
		}
		return os.WriteFile(filepath.Join(e.SaveDir, "Example Game.pure.zip"), []byte("fresh"), 0o644)
	}
	if env, err = Play(archive, "", "", true, nil, ""); err != nil {
		t.Fatal(err)
	}
	if !env.Temporary || got == kept {
		t.Errorf("fresh: save dir %s (temporary %v)", got, env.Temporary)
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Errorf("fresh save dir %s still there: %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(kept, "Example Game.pure.zip")); string(b) != "save" {
		t.Errorf("kept save = %q, want it untouched", b)
	}
}

func TestGuessOS(t *testing.T) {
	tests := []struct {
		name  string
		shell bool
		want  string
	}{
		{"dosbox_pure/Windows 98 (games)", false, "Windows 98"},
		{"Win98SE", false, "Windows 98"},
		{"dosbox_pure/Win95", false, "Windows 95"},
		{"Win2098", false, ""}, // digits running into digits aren't a version
		{"Windows 95", false, "Windows 95"},
		{"Windows ME", false, "Windows ME"},
		{"dosbox_pure/Win31", true, "Windows 3.1"},
		{"WFW311", true, "Windows 3.1"},
		{"Windows 3.0", true, "Windows 3.0"},
		{"My Shell", true, ""}, // a shell is not assumed to be Windows
		{"Custom", false, ""},
	}
	for _, tt := range tests {
		got := GuessOS(SystemFile{Name: tt.name, Shell: tt.shell})
		s := ""
		if got.Platform != 0 {
			s = got.String()
		}
		if s != tt.want {
			t.Errorf("GuessOS(%q) = %q, want %q", tt.name, s, tt.want)
		}
	}
}

func TestPlayRuntime(t *testing.T) {
	systemDir, _ := fakeDOSBoxPure(t)
	t.Setenv("HOME", t.TempDir())
	os.WriteFile(filepath.Join(systemDir, "Win98.img"), make([]byte, 64<<10), 0o644)
	os.WriteFile(filepath.Join(systemDir, "Win31.dosz"), zipBytes(t, map[string]string{"X": "x"}), 0o644)
	drop := filepath.Join(t.TempDir(), "Game.dosz")
	os.WriteFile(drop, zipBytes(t, map[string]string{
		"AUTOBOOT.DBP": "GAME.EXE", "DOSBOX.BAT": "x", "WINDOWS.BAT": "y", "GAME/GAME.EXE": "MZ",
	}), 0o644)
	iso := filepath.Join(t.TempDir(), "Disc.iso")
	os.WriteFile(iso, []byte("not a zip"), 0o644)

	tests := []struct {
		kind, name string
		with       string   // the file loaded; the session reports it dropped back
		wantFiles  []string // of the last session's content
		autoboot   string
		wantErr    string
	}{
		{"os", "Win98", "", nil, "O*Win98", ""},
		{"os", "Win98", drop, []string{"GAME/GAME.EXE", "WINDOWS.BAK"}, "O*Win98", ""},
		{"shell", "Win31", drop, []string{"GAME/GAME.EXE", "WINDOWS.BAT"}, "S*Win31", ""},
		{"os", "Win98", iso, []string{"Disc.iso"}, "O*Win98\r\n\r\nDisc.iso", ""},
		{"os", "Nope", "", nil, "", "not found"},
		{"shell", "Nope", "", nil, "", "not found"},
	}
	for _, tt := range tests {
		t.Run(tt.kind+"/"+tt.name, func(t *testing.T) {
			old := launch
			t.Cleanup(func() { launch = old })
			var files []string
			var autoboot string
			calls := 0
			launch = func(e Env, s *Session) error {
				if !s.AllowDrop {
					t.Error("AllowDrop not set")
				}
				files = nil
				zr, err := zip.OpenReader(s.Content)
				if err != nil {
					return err
				}
				defer zr.Close()
				for _, f := range zr.File {
					if f.Name == "AUTOBOOT.DBP" {
						rc, _ := f.Open()
						b, _ := io.ReadAll(rc)
						rc.Close()
						autoboot = string(b)
						continue
					}
					files = append(files, f.Name)
				}
				s.Dropped = "next"
				calls++
				return nil
			}
			_, dropped, err := PlayRuntime(tt.kind, tt.name, systemDir, nil, tt.with)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 || dropped != "next" {
				t.Errorf("%d sessions, dropped %q; want one, \"next\"", calls, dropped)
			}
			if autoboot != tt.autoboot {
				t.Errorf("AUTOBOOT.DBP = %q, want %q", autoboot, tt.autoboot)
			}
			sort.Strings(files)
			sort.Strings(tt.wantFiles)
			if strings.Join(files, ",") != strings.Join(tt.wantFiles, ",") {
				t.Errorf("files = %v, want %v", files, tt.wantFiles)
			}
		})
	}
}

func TestBootSystem(t *testing.T) {
	if got := bootSystem("", "Cork 1.2"); got != "Cork 1.2 (static)" {
		t.Errorf("bootSystem static = %q", got)
	}
	for boot, want := range map[string]string{
		"":                       "No runtime",
		"O*Windows 98 (games)":   "Windows 98 (games)",
		"S*sub/Windows 3.1.dosz": "Windows 3.1",
	} {
		if got := bootSystem(boot, ""); got != want {
			t.Errorf("bootSystem(%q) = %q, want %q", boot, got, want)
		}
	}
}
