package gui

import (
	"archive/zip"
	"github.com/DemiCloud/DemiGlass/ui"
	"golang.org/x/image/font"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/library"
	"github.com/DemiCloud/doszer/internal/manifest"
)

func TestRefilter(t *testing.T) {
	a := &app{scale: 1, h: 600, w: 800, games: games{list: []library.Game{
		{Path: "/r/b.dosz", Rel: "dos/b.dosz", Name: "Beta", Size: 30, PlayTime: time.Hour},
		{Path: "/r/a.dosz", Rel: "windows9x/a.dosz", Name: "alpha", System: "Windows 98", Size: 10, LastPlayed: time.Unix(200, 0)},
		{Path: "/r/c.dosz", Rel: "dos/c.dosz", Name: "Gamma", Size: 20, LastPlayed: time.Unix(100, 0), PlayTime: 2 * time.Hour},
	}}}
	names := func() (out []string) {
		for _, i := range a.view {
			out = append(out, a.list[i].Name)
		}
		return out
	}
	tests := []struct {
		query string
		sort  sortMode
		want  []string
	}{
		{"", sortName, []string{"alpha", "Beta", "Gamma"}},
		{"", sortLastPlayed, []string{"alpha", "Gamma", "Beta"}},
		{"", sortPlayTime, []string{"Gamma", "Beta", "alpha"}},
		{"", sortSize, []string{"Beta", "Gamma", "alpha"}},
		{"GAM", sortName, []string{"Gamma"}},
		{"windows 98", sortName, []string{"alpha"}},   // by system
		{"dos/", sortName, []string{"Beta", "Gamma"}}, // by folder
		{"nothing", sortName, nil},
	}
	for _, tt := range tests {
		a.search.Text, a.sort = tt.query, tt.sort
		a.refilter("/r/c.dosz")
		got := names()
		if len(got) != len(tt.want) {
			t.Errorf("%q %v: %v, want %v", tt.query, tt.sort, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("%q %v: %v, want %v", tt.query, tt.sort, got, tt.want)
				break
			}
		}
		if g := a.selected(); len(tt.want) > 0 && tt.query == "" && (g == nil || g.Name != "Gamma") {
			t.Errorf("%q %v: selection not kept: %+v", tt.query, tt.sort, g)
		}
	}
}

func TestLastError(t *testing.T) {
	tests := []struct{ out, want string }{
		{"[2026-11-25 10:00:00] ERROR: Game.dosz boots dosbox_pure/Win98 from the system directory\r\n", "Game.dosz boots dosbox_pure/Win98 from the system directory"},
		{"something\nexit status 2\n", "exit status 2"},
	}
	for _, tt := range tests {
		b := &tailBuffer{}
		b.Write([]byte(tt.out))
		if got := b.lastError(); got != tt.want {
			t.Errorf("lastError(%q) = %q, want %q", tt.out, got, tt.want)
		}
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{45 * time.Second: "45s", 12 * time.Minute: "12m", 3*time.Hour + 5*time.Minute: "3h 05m"} {
		if got := duration(d); got != want {
			t.Errorf("duration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSetupChoices(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Chdir(t.TempDir())
	newApp := func() *app {
		a := &app{scale: 1, w: 800, h: 600, runCh: make(chan runResult, 1)}
		a.initGames(guiState{})
		a.initSystems()
		a.initSettings()
		return a
	}
	files := func() []string {
		var out []string
		filepath.Walk(home, func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				out = append(out, p)
			}
			return nil
		})
		return out
	}

	// RetroDECK offered, first, only when its settings name its folders.
	if c := setupChoices(); c[0] == setupRetroDECK {
		t.Errorf("choices without RetroDECK: %v", c)
	}
	rd := t.TempDir()
	rdConfig := filepath.Join(home, config.RetroDECKConfig)
	os.MkdirAll(filepath.Dir(rdConfig), 0o755)
	os.WriteFile(rdConfig, []byte(`{"paths": {"roms_path": "`+rd+`", "bios_path": "`+rd+`"}}`), 0o644)
	if c := setupChoices(); c[0] != setupRetroDECK || len(c) != 4 {
		t.Errorf("choices with RetroDECK: %v", c)
	}
	os.Remove(rdConfig)

	// Don't save: nothing written, and what needed the setup isn't done.
	a := newApp()
	ran := false
	a.whenSetUp(func() { ran = true })
	a.setupChoose(setupNone)
	if ran || a.setup != nil || len(files()) != 0 || config.Configured() {
		t.Fatalf("don't save: ran %v, dialog %v, files %v", ran, a.setup, files())
	}

	// User profile: the config file and the data folders, then the
	// pending action.
	a.whenSetUp(func() { ran = true })
	a.setupChoose(setupUser)
	if !ran || a.setup != nil || !config.Configured() {
		t.Fatalf("user profile: ran %v, dialog %v, configured %v (%s)", ran, a.setup, config.Configured(), a.message)
	}
	if len(a.romDirs) != 1 || a.romDirs[0].Path != filepath.Join(home, "data", "doszer", "roms") {
		t.Errorf("ROM dirs %+v", a.romDirs)
	}
}

func TestSortFiles(t *testing.T) {
	g := &addGame{files: []*ui.Field{{}}}
	g.setFiles(0, []string{"/d/Game (USA) (Disc 10).zip", "/d/Game (USA) (Disc 2).zip", "/d/Game (USA) (Disc 1).zip"})
	g.addFile("/d/Game (USA) (Disc 2).zip") // dropped again: once
	var got []string
	for _, f := range g.files {
		got = append(got, filepath.Base(f.Text))
	}
	want := []string{"Game (USA) (Disc 1).zip", "Game (USA) (Disc 2).zip", "Game (USA) (Disc 10).zip"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("discs = %v, want %v", got, want)
	}
	if n := suggestName(g.files[0].Text); n != "Game" {
		t.Errorf("name = %q", n)
	}
}

func TestSuggestName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/d/Betrayal in Antara (USA) (Disc 1).cue", "Betrayal in Antara"},
		{"/d/ANTARA_1.iso", "Antara"},
		{"/d/MYST_CD2.iso", "Myst"},
		{"/d/WING_DISC1.iso", "Wing"},
		{"/d/FALCON3.ISO", "Falcon 3"},
		{"/d/DOOM2.iso", "Doom 2"},
		{"/d/SIMCITY2000.iso", "Simcity 2000"},
		{"/d/DUNE2000.iso", "Dune 2000"},
		{"/d/Quake 2.iso", "Quake 2"},
	}
	for _, tt := range tests {
		if got := suggestName(tt.in); got != tt.want {
			t.Errorf("suggestName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestEditForm(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\nname = 'Betrayal in Antara'\n[boot]\nos = 'dosbox_pure/Win98'\n"), "x")
	if err != nil {
		t.Fatal(err)
	}
	e := &editDialog{name: m.Name, m: m, bat: ui.NewTextArea(""), toml: ui.NewTextArea(""),
		files: map[string]bool{"SIERRA/INSTALL.REG": true, "SIERRA/ANTARA/ANTARAR.EXE": true}}
	e.fromManifest()
	a := &app{edit: e}
	if e.model != 2 || e.os != "dosbox_pure/Win98" {
		t.Fatalf("form %+v", e)
	}
	// Choosing the program and 256 colours writes WINDOWS.BAT as start would.
	e.program, e.colors256 = "SIERRA/ANTARA/ANTARAR.EXE", true
	a.regenerate()
	want := "@ECHO OFF\r\nSTART /W C:\\WINDOWS\\REGEDIT.EXE /S D:\\SIERRA\\INSTALL.REG\r\nSTART /W RUNDLL DESKCP16.DLL,QUICKRES_RUNDLLENTRY 640x480x8\r\nD:\r\nCD \\SIERRA\\ANTARA\r\nSTART /W ANTARAR.EXE\r\n"
	if got := e.bat.Text(); got != strings.ReplaceAll(want, "\r", "") && got != want {
		t.Errorf("WINDOWS.BAT =\n%q", got)
	}
	// Read back, the form finds them again.
	e.program, e.colors256 = "", false
	e.fromManifest()
	if e.program != "SIERRA/ANTARA/ANTARAR.EXE" || !e.colors256 {
		t.Errorf("parsed back: program %q, 256 colours %v", e.program, e.colors256)
	}
	// Switching to DOS keeps the manifest valid: one boot setting.
	e.model, e.exec = 0, `C:\GAME.EXE`
	e.toManifest()
	if m.Boot.OS != "" || m.Boot.Exec != `C:\GAME.EXE` {
		t.Errorf("boot %+v", m.Boot)
	}
}

func TestWarmInfo(t *testing.T) {
	dir := t.TempDir()
	game := filepath.Join(dir, "Game.dosz")
	base := filepath.Join(dir, "Base.dosp")
	os.WriteFile(game, []byte("zip"), 0o644)
	os.WriteFile(base, []byte("zip"), 0o644)
	for _, tt := range []struct {
		args []string
		want []string
	}{
		{[]string{"repack", game, game}, []string{game, game}},
		{[]string{"repack", "--manifest", filepath.Join(dir, "m.toml"), game, filepath.Join(dir, "Gone.dosz")}, []string{game}},
		{[]string{"set", "--parent", "Base.dosp", game}, []string{game}},
		{[]string{"convert", "--to", "dosp", base}, []string{base}},
		{[]string{"info", game}, nil},
		{[]string{"verify", game}, nil},
		{nil, nil},
	} {
		a := &app{}
		a.warmCh = make(chan string, 8)
		a.warmInfo(tt.args)
		close(a.warmCh)
		var got []string
		for p := range a.warmCh {
			got = append(got, p)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("warmInfo(%q) queued %q, want %q", tt.args, got, tt.want)
		}
	}
}

// TestEditMachine: the form's CPU limit and startup keys go into the
// manifest; a year replaces another speed key, Default removes it.
func TestEditMachine(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\nname = \"G\"\n[boot]\nexec = 'C:\\G.EXE'\n[machine]\ncpu_cycles = 20000\nmem_ems = false\n"), "G")
	if err != nil {
		t.Fatal(err)
	}
	e := &editDialog{m: m, bat: ui.NewTextArea(""), toml: ui.NewTextArea("")}
	e.fromManifest()
	e.cpuYear = 1995
	e.keys.Set("(wait:1000)(enter)")
	e.toManifest()
	if _, ok := m.Machine["cpu_cycles"]; ok || m.Machine["cpu_max_year"] != int64(1995) || m.Machine["mem_ems"] != false || m.Boot.Input != "(wait:1000)(enter)" {
		t.Errorf("machine %v, input %q", m.Machine, m.Boot.Input)
	}
	e.cpuYear = 0
	e.toManifest()
	if _, ok := m.Machine["cpu_max_year"]; ok {
		t.Errorf("Default kept cpu_max_year: %v", m.Machine)
	}
}

// TestSameSizes: an edit that keeps the padded DOSZ.TOML's size keeps a
// D: save applying; one past the block, or an unpadded archive, doesn't.
func TestSameSizes(t *testing.T) {
	m, err := manifest.Parse([]byte("format = 1\nname = \"Game\"\n[boot]\nos = \"a/Win98\"\n"), "Game")
	if err != nil {
		t.Fatal(err)
	}
	write := func(toml []byte) string {
		p := filepath.Join(t.TempDir(), "Game.dosz")
		f, _ := os.Create(p)
		zw := zip.NewWriter(f)
		w, _ := zw.Create("DOSZ.TOML")
		w.Write(toml)
		zw.Close()
		f.Close()
		return p
	}
	padded, _ := build.EmbeddedManifest(m, m.Name)
	p := write(padded)

	ids := *m
	ids.IDs = manifest.IDs{Wikidata: "Q389138", MobyGames: 695}
	ids.Name = "Game Renamed"
	if !sameSizes(p, &ids, nil) {
		t.Error("a small edit changed the padded size")
	}
	big := *m
	big.Notes = strings.Repeat("x", 5000)
	if sameSizes(p, &big, nil) {
		t.Error("an edit past the block kept the size")
	}
	if sameSizes(write([]byte("format = 1\nname = \"Game\"\n")), &ids, nil) {
		t.Error("an unpadded archive kept the size")
	}
}

func TestDialogModal(t *testing.T) {
	a := &app{scale: 1, w: 800, h: 600, dirty: true, faces: map[faceKey]font.Face{}, icons: map[string]*texture{},
		selText: map[string][]string{}, selSeps: map[string][]string{}}
	sim := ui.NewSim(ui.Config{Title: "t", Root: &root{a}}, 800, 600)
	defer sim.Close()
	a.ui = sim.App()
	sim.Frame()
	pressed := false
	a.openDialog(&dialog{title: "Sure", lines: []string{"Delete it?"}, buttons: []dialogButton{
		{label: "Cancel"}, {label: "Delete", style: btnAccent, fn: func() { pressed = true }},
	}})
	sim.Frame()
	if !sim.Has("Delete it?") {
		t.Fatal("dialog text not shown")
	}
	sim.Key(scEscape)
	if a.dialog != nil || sim.Has("Delete it?") || pressed {
		t.Fatalf("Esc: dialog=%v pressed=%v", a.dialog, pressed)
	}
	a.openDialog(&dialog{title: "Sure", lines: []string{"Delete it?"}, buttons: []dialogButton{
		{label: "Cancel"}, {label: "Delete", style: btnAccent, fn: func() { pressed = true }},
	}})
	sim.Frame()
	sim.Key(scReturn)
	if a.dialog != nil || !pressed {
		t.Fatalf("Enter: dialog=%v pressed=%v", a.dialog, pressed)
	}
}
