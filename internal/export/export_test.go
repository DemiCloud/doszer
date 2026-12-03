package export

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/install"
)

var retroDECK, plain = Layouts[0], Layouts[1]

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, content := range files {
		fw, _ := w.Create(name)
		fw.Write([]byte(content))
	}
	w.Close()
	f.Close()
}

// TestPlan: a game goes into its system's folder with its parent beside
// it and its image into bios; a second export finds it all the same; an
// archive that changed is kept unless overwrite, an image always.
func TestPlan(t *testing.T) {
	src, sys, dest := t.TempDir(), t.TempDir(), t.TempDir()
	writeZip(t, filepath.Join(src, "Base.dosp"), map[string]string{"AUTOBOOT.DBP": "O*dosbox_pure/Windows 98\n", "X.DLL": "x"})
	writeZip(t, filepath.Join(src, "Game.dosz"), map[string]string{"Base.dosp.parent": "", "GAME.EXE": "MZ"})
	writeZip(t, filepath.Join(src, "Old.dosz"), map[string]string{"AUTOBOOT.DBP": "S*Win31\n"})
	writeZip(t, filepath.Join(src, "Plain.dosz"), map[string]string{"AUTOBOOT.DBP": "C:\\GAME.EXE\n"})
	img := filepath.Join(sys, "dosbox_pure", "Windows 98.vhd")
	os.MkdirAll(filepath.Dir(img), 0o755)
	os.WriteFile(img, make([]byte, 7<<20), 0o644)
	tg := Target{Layout: retroDECK, ROMs: filepath.Join(dest, "roms"), BIOS: filepath.Join(dest, "bios")}
	archives := []string{filepath.Join(src, "Game.dosz"), filepath.Join(src, "Old.dosz"), filepath.Join(src, "Plain.dosz")}

	actions := func(steps []Step) []string {
		var out []string
		for _, s := range steps {
			rel, _ := filepath.Rel(dest, s.To)
			out = append(out, s.Action+" "+filepath.ToSlash(rel))
		}
		return out
	}
	steps, err := Plan(archives, sys, tg, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"copy roms/windows9x/Game.dosz",
		"copy roms/windows9x/Base.dosp",
		"copy bios/dosbox_pure/Windows 98.vhd",
		"copy roms/windows3x/Old.dosz",
		"missing bios/Win31",
		"copy roms/dos/Plain.dosz",
	}
	if got := actions(steps); !reflect.DeepEqual(got, want) {
		t.Fatalf("first export:\n got %q\nwant %q", got, want)
	}
	if err := Apply(steps, nil); err != nil {
		t.Fatal(err)
	}
	steps, _ = Plan(archives[:1], sys, tg, false)
	if got, want := actions(steps), []string{"same roms/windows9x/Game.dosz", "same roms/windows9x/Base.dosp", "same bios/dosbox_pure/Windows 98.vhd"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second export:\n got %q\nwant %q", got, want)
	}

	// A shell not here but there already is no problem.
	os.MkdirAll(filepath.Join(tg.BIOS), 0o755)
	writeZip(t, filepath.Join(tg.BIOS, "Win31.dosz"), map[string]string{"WINDOWS/WIN.COM": "x"})
	steps, _ = Plan(archives[1:2], sys, tg, false)
	if got, want := actions(steps), []string{"same roms/windows3x/Old.dosz", "same bios/Win31.dosz"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("shell there already:\n got %q\nwant %q", got, want)
	}

	writeZip(t, filepath.Join(src, "Game.dosz"), map[string]string{"Base.dosp.parent": "", "GAME.EXE": "MZ2"})
	os.WriteFile(img, make([]byte, 8<<20), 0o644)
	for _, tt := range []struct {
		overwrite bool
		want      []string
	}{
		{false, []string{"conflict roms/windows9x/Game.dosz", "same roms/windows9x/Base.dosp", "conflict bios/dosbox_pure/Windows 98.vhd"}},
		{true, []string{"replace roms/windows9x/Game.dosz", "same roms/windows9x/Base.dosp", "conflict bios/dosbox_pure/Windows 98.vhd"}},
	} {
		steps, _ = Plan(archives[:1], sys, tg, tt.overwrite)
		if got := actions(steps); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("changed, overwrite %v:\n got %q\nwant %q", tt.overwrite, got, tt.want)
		}
	}
}

// TestZip: the same layout into a ZIP, archives stored and images
// deflated, filtered by system, never replacing a file.
func TestZip(t *testing.T) {
	src, sys, out := t.TempDir(), t.TempDir(), t.TempDir()
	writeZip(t, filepath.Join(src, "Base.dosp"), map[string]string{"AUTOBOOT.DBP": "O*dosbox_pure/Windows 98\n"})
	writeZip(t, filepath.Join(src, "Game.dosz"), map[string]string{"Base.dosp.parent": "", "GAME.EXE": "MZ"})
	writeZip(t, filepath.Join(src, "Old.dosz"), map[string]string{"AUTOBOOT.DBP": "S*Win31\n"})
	writeZip(t, filepath.Join(src, "Plain.dosz"), map[string]string{"AUTOBOOT.DBP": "C:\\GAME.EXE\n"})
	img := filepath.Join(sys, "dosbox_pure", "Windows 98.vhd")
	os.MkdirAll(filepath.Dir(img), 0o755)
	os.WriteFile(img, make([]byte, 7<<20), 0o644)
	all := []string{filepath.Join(src, "Game.dosz"), filepath.Join(src, "Old.dosz"), filepath.Join(src, "Plain.dosz")}

	for _, tt := range []struct {
		systems []string
		want    []string
	}{
		{install.Systems, []string{"Game.dosz", "Old.dosz", "Plain.dosz"}},
		{[]string{"dos"}, []string{"Plain.dosz"}},
		{[]string{"windows3x", "windows9x"}, []string{"Game.dosz", "Old.dosz"}},
		{nil, nil},
	} {
		var got []string
		for _, a := range Filter(all, tt.systems, "") {
			got = append(got, filepath.Base(a))
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Filter(%v) = %q, want %q", tt.systems, got, tt.want)
		}
	}

	for _, tt := range []struct {
		flat bool
		want []string
	}{
		{true, []string{
			"copy roms/Game.dosz",
			"copy roms/Base.dosp",
			"copy bios/dosbox_pure/Windows 98.vhd",
			"copy roms/Old.dosz",
			"missing bios/Win31",
			"copy roms/Plain.dosz",
		}},
	} {
		steps, err := Plan(all, sys, plain.Zip(), false)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for _, s := range steps {
			plan = append(plan, s.Action+" "+s.To)
		}
		if !reflect.DeepEqual(plan, tt.want) {
			t.Errorf("flat %v:\n got %q\nwant %q", tt.flat, plan, tt.want)
		}
	}

	// Two games of one name, from different folders: one place for both.
	other := t.TempDir()
	writeZip(t, filepath.Join(other, "Plain.dosz"), map[string]string{"AUTOBOOT.DBP": "C:\\GAME.EXE\n"})
	if _, err := Plan(append(all, filepath.Join(other, "Plain.dosz")), sys, plain.Zip(), false); err == nil {
		t.Error("Plan put two files in one place")
	}

	steps, err := Plan(all, sys, retroDECK.Zip(), false)
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for _, s := range steps {
		plan = append(plan, s.Action+" "+s.To)
	}
	want := []string{
		"copy roms/windows9x/Game.dosz",
		"copy roms/windows9x/Base.dosp",
		"copy bios/dosbox_pure/Windows 98.vhd",
		"copy roms/windows3x/Old.dosz",
		"missing bios/Win31",
		"copy roms/dos/Plain.dosz",
	}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("plan:\n got %q\nwant %q", plan, want)
	}

	day := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	path := ZipName(out, day)
	if filepath.Base(path) != "doszer 2026-11-26.zip" {
		t.Errorf("ZipName = %s", path)
	}
	if err := WriteZip(path, steps, nil); err != nil {
		t.Fatal(err)
	}
	if next := filepath.Base(ZipName(out, day)); next != "doszer 2026-11-26 (2).zip" {
		t.Errorf("ZipName with one there = %s", next)
	}
	if err := WriteZip(path, steps, nil); err == nil {
		t.Error("WriteZip replaced a file")
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	methods := map[string]uint16{}
	for _, f := range r.File {
		methods[f.Name] = f.Method
	}
	wantMethods := map[string]uint16{
		"roms/windows9x/Game.dosz":        zip.Store,
		"roms/windows9x/Base.dosp":        zip.Store,
		"bios/dosbox_pure/Windows 98.vhd": zip.Deflate,
		"roms/windows3x/Old.dosz":         zip.Store,
		"roms/dos/Plain.dosz":             zip.Store,
	}
	if !reflect.DeepEqual(methods, wantMethods) {
		t.Errorf("entries %v, want %v", methods, wantMethods)
	}
	if left, _ := filepath.Glob(filepath.Join(out, ".doszer-export-*")); len(left) > 0 {
		t.Errorf("temporary files left: %q", left)
	}
}

// TestFind: RetroDECK's folders come from its settings only; a layout
// without a frontend, or a folder RetroDECK's settings don't name, takes
// --dir (At).
func TestFind(t *testing.T) {
	mk := func(dirs ...string) {
		for _, d := range dirs {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct {
		name     string
		settings string // retrodeck.json's rd_home_path, under home; "" for no settings
		roots    []string
		want     string // the root found, under home; "" for none
	}{
		{"settings' root", "Emulation/retrodeck", []string{"retrodeck", "Emulation/retrodeck"}, "Emulation/retrodeck"},
		{"no settings", "", []string{"retrodeck"}, ""},
		{"settings' root missing", "gone", []string{"retrodeck"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			for _, r := range c.roots {
				mk(filepath.Join(home, r, "roms"), filepath.Join(home, r, "bios"))
			}
			if c.settings != "" {
				cfg := filepath.Join(home, config.RetroDECKConfig)
				mk(filepath.Dir(cfg))
				data := fmt.Sprintf(`{"paths":{"rd_home_path":%q}}`, filepath.Join(home, c.settings))
				if err := os.WriteFile(cfg, []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := retroDECK.Find()
			if c.want == "" {
				if err == nil {
					t.Fatalf("found %s, want none", got.ROMs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(home, c.want, "roms"); got.ROMs != want || got.Layout.Name != "retrodeck" {
				t.Errorf("ROMs = %s (%s), want %s", got.ROMs, got.Layout.Name, want)
			}
		})
	}
	if _, err := plain.Find(); err == nil {
		t.Error("found a plain folder")
	}
	root := t.TempDir()
	if _, err := plain.At(root); err == nil {
		t.Error("At took a folder without roms and bios")
	}
	mk(filepath.Join(root, "roms"), filepath.Join(root, "bios"))
	if tg, err := plain.At(root); err != nil || tg.ROMs != filepath.Join(root, "roms") {
		t.Errorf("At = %+v, %v", tg, err)
	}
	if _, err := LayoutNamed("zip"); err == nil {
		t.Error("LayoutNamed took zip")
	}
}

// TestPlanSaves: a game's saves go to <Saves>/<system>; by modification
// time, one missing there is copied, one older replaced, one newer kept.
func TestPlanSaves(t *testing.T) {
	roms, saves, local := t.TempDir(), t.TempDir(), t.TempDir()
	game := filepath.Join(roms, "Game.dosz")
	writeZip(t, game, map[string]string{"GAME.EXE": "MZ"})
	old := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	newer := old.Add(48 * time.Hour)
	put := func(dir, name, data string, when time.Time) {
		p := filepath.Join(dir, name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(p, []byte(data), 0o644)
		os.Chtimes(p, when, when)
	}
	put(local, "Game.pure.zip", "local c", newer)       // older there: replaced
	put(local, "Game-CDRIVE.sav", "local cdrive", old)  // newer there: kept
	put(local, "Game-0A1B2C3D.sav", "local d", old)     // not there: copied
	put(local, "Game.txt", "not a save", old)           // not a save
	put(local, "Other.pure.zip", "another game's", old) // another game's
	dos := filepath.Join(saves, "dos")
	put(dos, "Game.pure.zip", "remote c", old)
	put(dos, "Game-CDRIVE.sav", "remote cdrive", newer)

	tg := Target{Layout: retroDECK, ROMs: t.TempDir(), BIOS: t.TempDir(), Saves: saves}
	steps := PlanSaves([]string{game}, "", tg, func(string) string { return local })
	got := map[string]string{}
	for _, s := range steps {
		if filepath.Dir(s.To) != dos {
			t.Errorf("%s: not in %s", s.To, dos)
		}
		got[filepath.Base(s.To)] = s.Action
	}
	want := map[string]string{"Game.pure.zip": Replace, "Game-CDRIVE.sav": Newer, "Game-0A1B2C3D.sav": Copy}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("actions = %v, want %v", got, want)
	}
	if err := Apply(steps, nil); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Game.pure.zip": "local c", "Game-CDRIVE.sav": "remote cdrive", "Game-0A1B2C3D.sav": "local d"} {
		if b, _ := os.ReadFile(filepath.Join(dos, name)); string(b) != want {
			t.Errorf("%s = %q, want %q", name, b, want)
		}
	}
}

// TestPrune: a sync deletes archives in the exported systems' folders
// that the export doesn't hold, and nothing else.
func TestPrune(t *testing.T) {
	root := t.TempDir()
	tg := Target{Layout: retroDECK, ROMs: filepath.Join(root, "roms"), BIOS: filepath.Join(root, "bios")}
	for _, f := range []string{"dos/Kept.dosz", "dos/Gone.dosz", "dos/Gone.dosp", "dos/gamelist.xml", "windows9x/Other.dosz", "windows3x/Elsewhere.dosz"} {
		p := filepath.Join(tg.ROMs, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	os.MkdirAll(filepath.Join(tg.BIOS, "dosbox_pure"), 0o755)
	os.WriteFile(filepath.Join(tg.BIOS, "dosbox_pure", "Win98.vhd"), []byte("x"), 0o644)
	exported := []Step{{What: "game", To: filepath.Join(tg.ROMs, "dos", "Kept.dosz"), Action: Same}}

	steps := Prune(exported, tg, []string{"dos", "windows9x"})
	var got []string
	for _, s := range steps {
		r, _ := filepath.Rel(tg.ROMs, s.To)
		got = append(got, filepath.ToSlash(r)+" "+s.Action)
	}
	sort.Strings(got)
	want := []string{"dos/Gone.dosp delete", "dos/Gone.dosz delete", "windows9x/Other.dosz delete"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("prune = %v, want %v", got, want)
	}
	if err := Apply(steps, nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"roms/dos/Kept.dosz", "roms/dos/gamelist.xml", "roms/windows3x/Elsewhere.dosz", "bios/dosbox_pure/Win98.vhd"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
			t.Errorf("%s was deleted", f)
		}
	}
	if _, err := os.Stat(filepath.Join(tg.ROMs, "dos", "Gone.dosz")); err == nil {
		t.Error("Gone.dosz kept")
	}
}

// TestPrunePlain: without system folders, a sync looks in the ROM folder
// itself, not below it.
func TestPrunePlain(t *testing.T) {
	root := t.TempDir()
	tg := Target{Layout: plain, ROMs: filepath.Join(root, "roms"), BIOS: filepath.Join(root, "bios")}
	for _, f := range []string{"Kept.dosz", "Gone.dosz", "dos/Below.dosz"} {
		p := filepath.Join(tg.ROMs, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	exported := []Step{{What: "game", To: filepath.Join(tg.ROMs, "Kept.dosz"), Action: Same}}
	steps := Prune(exported, tg, install.Systems)
	if len(steps) != 1 || filepath.Base(steps[0].To) != "Gone.dosz" {
		t.Errorf("prune = %+v, want Gone.dosz alone", steps)
	}
}
