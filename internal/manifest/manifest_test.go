package manifest

import (
	"archive/zip"
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

const validFull = `
format = 1
name   = "Example Game"
notes  = "Test manifest."
x-tool = "ignored"

[boot]
os     = "dosbox_pure/Win98"
parent = "Shared.shell"
disc   = "Example Game (Disc 1)"
skip   = 120

[layout]
trim    = ["**/*.HLP", "**/UNINST*.*"]
flatten = true

[[layout.rewrite]]
from  = 'C:\STUDIO\GAME'
to    = 'D:\GAME'
files = ["**/*.INI"]

[pack]
store = ["iso", "bin"]
audio = "wav"

[[source.media]]
id     = "disc1"
label  = "Example Game (Disc 1).cue"
redump = "http://redump.org/disc/0/"
x-note = "ignored"
tracks = [
  { type = "data",  sha1 = "0123456789abcdef0123456789abcdef01234567" },
  { type = "audio", sha1 = "89abcdef0123456789abcdef0123456789abcdef" },
]

[[extract]]
media = "disc1"
from  = "RESOURCE"
to    = "GAME/RESOURCE"

[[file]]
path = "WINDOWS.BAT"
text = "@ECHO OFF\nD:\\GAME\\GAME.EXE\n"

[icon]
media = "disc1"
path  = "SETUP/GAME.EXE"
index = 1
`

func TestParseValid(t *testing.T) {
	m, err := Parse([]byte(validFull), "source-dir")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if m.Name != "Example Game" {
		t.Errorf("Name = %q, want %q", m.Name, "Example Game")
	}
	if m.Model() != ModelOS {
		t.Errorf("Model = %v, want %v", m.Model(), ModelOS)
	}
	if m.AudioEncoding() != AudioWAV {
		t.Errorf("AudioEncoding = %q, want %q", m.AudioEncoding(), AudioWAV)
	}
	if m.Boot.Skip == nil || *m.Boot.Skip != 120 {
		t.Errorf("Boot.Skip = %v, want 120", m.Boot.Skip)
	}
	if got := len(m.Source.Media[0].Tracks); got != 2 {
		t.Errorf("tracks = %d, want 2", got)
	}
}

func TestParseDefaults(t *testing.T) {
	m, err := Parse([]byte("format = 1\n"), "My Game")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if m.Name != "My Game" {
		t.Errorf("Name = %q, want default %q", m.Name, "My Game")
	}
	if m.Model() != ModelPlain {
		t.Errorf("Model = %v, want %v", m.Model(), ModelPlain)
	}
	if m.AudioEncoding() != AudioOgg {
		t.Errorf("AudioEncoding = %q, want %q", m.AudioEncoding(), AudioOgg)
	}
}

func TestParseDiscAlone(t *testing.T) {
	if _, err := Parse([]byte("format = 1\n[boot]\ndisc = \"Disc 2\"\n"), "g"); err != nil {
		t.Fatalf("disc without a startup mode should be valid: %v", err)
	}
}

func TestParseInvalid(t *testing.T) {
	tests := []struct {
		name    string
		toml    string
		wantErr string
	}{
		{"wrong format", "format = 2", "format: must be 1"},
		{"missing format", `name = "x"`, "format: must be 1"},
		{"unknown top-level key", "format = 1\nnmae = \"x\"", `unknown key "nmae"`},
		{"unknown nested key", "format = 1\n[boot]\nparnet = \"a.shell\"", `unknown key "boot.parnet"`},
		{"unknown key in array table", "format = 1\n[[extract]]\nmedia = \"a\"\nfrom = \"/\"\nto = \"x\"\nsrc = \"y\"", `unknown key "extract[0].src"`},
		{"two startup modes", "format = 1\n[boot]\nos = \"a/Win98\"\nshell = \"a/Win31\"", "at most one of exec, shell and os"},
		{"os with extension", "format = 1\n[boot]\nos = \"dosbox_pure/Win98.vhd\"", "must not include the file extension"},
		{"shell with backslash", "format = 1\n[boot]\nshell = 'dosbox_pure\\Win31'", "must use / as separator"},
		{"absolute os", "format = 1\n[boot]\nos = \"/abs/Win98\"", "must be relative to the system directory"},
		{"parent with path", "format = 1\n[boot]\nparent = \"x/Shared.shell\"", "must be a bare file name"},
		{"parent without extension", "format = 1\n[boot]\nparent = \"Shared\"", "must include an extension"},
		{"exec with CR/LF", "format = 1\n[boot]\nexec = \"C:\\\\GAME.COM\\r\\nO*Windows 98\"", "boot.exec: must not contain control characters"},
		{"os with LF", "format = 1\n[boot]\nos = \"Windows 98\\nV*evil\"", "boot.os: must not contain control characters"},
		{"disc with CR/LF", "format = 1\n[boot]\ndisc = \"a\\r\\nO*evil\"", "boot.disc: must not contain control characters"},
		{"shell with tab", "format = 1\n[boot]\nshell = \"a\\tb\"", "boot.shell: must not contain control characters"},
		{"parent with ESC", "format = 1\n[boot]\nparent = \"a\\u001b[2Jb.dosz\"", "boot.parent: must not contain control characters"},
		{"parent with colon", "format = 1\n[boot]\nparent = \"a:b.dosz\"", "boot.parent: must not contain any of"},
		{"parent device name", "format = 1\n[boot]\nparent = \"NUL.dosz\"", "boot.parent: must not be a device name"},
		{"skip without startup", "format = 1\n[boot]\nskip = 10", "requires one of exec, shell or os"},
		{"negative skip", "format = 1\n[boot]\nexec = 'C:\\G.EXE'\nskip = -1", "must not be negative"},
		{"trim with dotdot", "format = 1\n[layout]\ntrim = [\"../x\"]", `must not have a ".." component`},
		{"file path with dot", "format = 1\n[[file]]\npath = \"GAME/./X.TXT\"\ntext = \"\"", `file[0].path: must not have a "." component`},
		{"file path leading dot", "format = 1\n[[file]]\npath = \"./X.TXT\"\ntext = \"\"", `file[0].path: must not have a "." component`},
		{"file path is dot", "format = 1\n[[file]]\npath = \".\"\ntext = \"\"", `file[0].path: must not have a "." component`},
		{"file path doubled slash", "format = 1\n[[file]]\npath = \"GAME//X.TXT\"\ntext = \"\"", "file[0].path: must not have an empty component"},
		{"file path trailing slash", "format = 1\n[[file]]\npath = \"GAME/X.TXT/\"\ntext = \"\"", "file[0].path: must not have an empty component"},
		{"file paths differing in case", "format = 1\n[[file]]\npath = \"A.TXT\"\ntext = \"\"\n[[file]]\npath = \"a.txt\"\ntext = \"\"", `file[1].path: "a.txt" is file[0]'s`},
		{"file path backslash", "format = 1\n[[file]]\npath = 'GAME\\X.TXT'\ntext = \"\"", "file[0].path: must use / as separator"},
		{"extract to with dot", "format = 1\n[[source.media]]\nid = \"a\"\ntracks = [{type=\"data\",sha1=\"0123456789abcdef0123456789abcdef01234567\"}]\n[[extract]]\nmedia = \"a\"\nfrom = \"/\"\nto = \"GAME/.\"", `extract[0].to: must not have a "." component`},
		{"extract from absolute", "format = 1\n[[source.media]]\nid = \"a\"\ntracks = [{type=\"data\",sha1=\"0123456789abcdef0123456789abcdef01234567\"}]\n[[extract]]\nmedia = \"a\"\nfrom = \"/RESOURCE\"\nto = \"GAME\"", "extract[0].from: must not have an empty component"},
		{"trim pattern with dot", "format = 1\n[layout]\ntrim = [\"./*.TXT\"]", `layout.trim[0]: must not have a "." component`},
		{"rewrite files trailing slash", "format = 1\n[[layout.rewrite]]\nfrom = \"a\"\nto = \"b\"\nfiles = [\"GAME/\"]", "layout.rewrite[0].files[0]: must not have an empty component"},
		{"os doubled slash", "format = 1\n[boot]\nos = \"dosbox_pure//Win98\"", "boot.os: must not have an empty component"},
		{"trim absolute", "format = 1\n[layout]\ntrim = [\"/x\"]", "must be relative"},
		{"rewrite without files", "format = 1\n[[layout.rewrite]]\nfrom = \"a\"\nto = \"b\"", "files: must not be empty"},
		{"store with dot", "format = 1\n[pack]\nstore = [\".iso\"]", "without a leading dot"},
		{"bad audio", "format = 1\n[pack]\naudio = \"flac\"", `pack.audio: must be "ogg" or "wav"`},
		{"duplicate media id", "format = 1\n[[source.media]]\nid = \"a\"\ntracks = [{type=\"data\",sha1=\"0123456789abcdef0123456789abcdef01234567\"}]\n[[source.media]]\nid = \"a\"\ntracks = [{type=\"data\",sha1=\"0123456789abcdef0123456789abcdef01234567\"}]", `duplicate id "a"`},
		{"uppercase sha1", "format = 1\n[[source.media]]\nid = \"a\"\ntracks = [{type=\"data\",sha1=\"0123456789ABCDEF0123456789abcdef01234567\"}]", "40 lowercase hexadecimal"},
		{"bad track type", "format = 1\n[[source.media]]\nid = \"a\"\ntracks = [{type=\"video\",sha1=\"0123456789abcdef0123456789abcdef01234567\"}]", `must be "data" or "audio"`},
		{"extract unknown media", "format = 1\n[[extract]]\nmedia = \"nope\"\nfrom = \"/\"\nto = \"x\"", `unknown media id "nope"`},
		{"file without text", "format = 1\n[[file]]\npath = \"A.BAT\"", "text: must be set"},
		{"invalid toml", "format = = 1", "DOSZ.TOML"},
		{"unknown pad control", "format = 1\n[[input.pad]]\nz = \"space\"", `unknown key "input.pad[0].z"`},
		{"unknown pad action", "format = 1\n[[input.pad]]\nb = \"spcae Fire\"", `input.pad[0].b: unknown action "spcae"`},
		{"too many pad actions", "format = 1\n[[input.pad]]\n[[input.pad]]\na = \"q+w+e+r+t\"", "input.pad[1].a: at most 4 actions"},
		{"wheel in wheel item", "format = 1\n[[input.pad]]\nwheel = [\"f1\", \"wheel\"]", "input.pad[0].wheel[1]: must not contain"},
		{"icon without path", "format = 1\n[icon]\nindex = 1", "icon.path: must be set"},
		{"icon unknown media", "format = 1\n[icon]\npath = \"A.ICO\"\nmedia = \"x\"", `icon.media: unknown media id "x"`},
		{"icon negative index", "format = 1\n[icon]\npath = \"A.EXE\"\nindex = -1", "icon.index: must not be negative"},
		{"icon backslash", "format = 1\n[icon]\npath = 'GAME\\A.ICO'", "icon.path: must use / as separator"},
		{"icon unknown key", "format = 1\n[icon]\npath = \"A.ICO\"\nfile = \"x\"", `unknown key "icon.file"`},
		{"too many pads", "format = 1" + strings.Repeat("\n[[input.pad]]", 9), "input.pad: at most 8 entries"},
		{"input without startup", "format = 1\n[boot]\ninput = \"(enter)\"", "boot.input: requires one of exec, shell or os"},
		{"input with skip", "format = 1\n[boot]\nos = \"a/Win98\"\nskip = 10\ninput = \"(enter)\"", "boot.input: must not be combined with skip"},
		{"input with a space", "format = 1\n[boot]\nexec = 'C:\\G.EXE'\ninput = \"echo hi\"", "a space is typed as (space)"},
		{"input unknown key", "format = 1\n[boot]\nexec = 'C:\\G.EXE'\ninput = \"(entr)\"", "(entr): not a key name"},
		{"input wait without time", "format = 1\n[boot]\nexec = 'C:\\G.EXE'\ninput = \"(wait)\"", "(wait): needs milliseconds"},
		{"input unclosed", "format = 1\n[boot]\nexec = 'C:\\G.EXE'\ninput = \"(enter\"", "unclosed"},
		{"input untypable", "format = 1\n[boot]\nexec = 'C:\\G.EXE'\ninput = \"é\"", "can't be typed"},
		{"ids bad wikidata", "format = 1\n[ids]\nwikidata = \"389138\"", "ids.wikidata: must be Q and digits"},
		{"ids negative moby", "format = 1\n[ids]\nmobygames = -1", "ids.mobygames: must be at least 1"},
		{"ids pcgw space", "format = 1\n[ids]\npcgamingwiki = \"Betrayal in Antara\"", "ids.pcgamingwiki: must not contain spaces"},
		{"ids igdb upper", "format = 1\n[ids]\nigdb = \"Betrayal\"", "ids.igdb: must be lower-case"},
		{"ids unknown key", "format = 1\n[ids]\nsteam = 1", `unknown key "ids.steam"`},
		{"install without exec", "format = 1\n[install]\ninput = \"(enter)\"", "install.step: at least one installer is required"},
		{"install exec control", "format = 1\n[[install.step]]\nexec = \"D:\\\\I.EXE\\u0007\"\n[install]", "install.step[0].exec: must not contain control"},
		{"install input space", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\ninput = \"a b\"", "install.input: a space is typed as (space)"},
		{"install input bad key", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\ninput = \"(entr)\"", "install.input: (entr): not a key name"},
		{"install timeout negative", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\ntimeout = -1", "install.timeout: must be 1 to 3600"},
		{"install timeout too long", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\ntimeout = 3601", "install.timeout: must be 1 to 3600"},
		{"install unknown key", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\nskip = 1", `unknown key "install.skip"`},
		{"install unknown media", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\nmedia = [\"x\"]", `install.media: unknown media id "x"`},
		{"install expect short", "format = 1\n[[install.step]]\nexec = 'D:\\I.EXE'\n[install]\nexpect = \"abc\"", "install.expect: must be 64 lowercase"},
		{"machine unknown key", "format = 1\n[machine]\ncpu_speed = 1", `unknown key "machine.cpu_speed"`},
		{"machine bad enum", "format = 1\n[machine]\nsound_card = \"sb64\"", "machine.sound_card: must be one of"},
		{"machine int as string", "format = 1\n[machine]\ncpu_year = \"1995\"", "machine.cpu_year: must be an integer"},
		{"machine year too early", "format = 1\n[machine]\ncpu_year = 1960", "at least 1970"},
		{"machine memory not KB", "format = 1\n[machine]\nmem_size = 1000", "machine.mem_size: must be a positive multiple of 1024"},
		{"machine two speeds", "format = 1\n[machine]\ncpu_year = 1995\ncpu_max_cycles = 20000", "at most one of cpu_cycles"},
		{"machine bool as string", "format = 1\n[machine]\nmem_ems = \"false\"", "machine.mem_ems: must be true or false"},
		{"machine port not hex", "format = 1\n[machine]\nsound_port = \"22g\"", "machine.sound_port: must be a string of hexadecimal digits"},
		{"machine midi comment", "format = 1\n[machine]\nsound_midi = \"Font #2\"", `machine.sound_midi: must not contain " #"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.toml), "g")
			if err == nil {
				t.Fatalf("Parse succeeded, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseReportsAllErrors(t *testing.T) {
	_, err := Parse([]byte("format = 1\n[boot]\nskip = -1\nparent = \"x/y\""), "g")
	if err == nil {
		t.Fatal("Parse succeeded, want errors")
	}

	for _, want := range []string{"must not be negative", "requires one of", "bare file name"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q is missing %q", err, want)
		}
	}
}

func TestParseInputPadRoundTrip(t *testing.T) {
	src := `format = 1
[[input.pad]]
b = "space Fire"
lstick_left = "joy_left"
lstick_right = "joy_right"
l3 = "menu"
wheel = ["f1 Help"]

[[input.pad]]
`
	m, err := Parse([]byte(src), "g")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Input.Pad) != 2 {
		t.Fatalf("%d pads, want 2", len(m.Input.Pad))
	}
	p := m.Input.Pad[0].Padmap()
	if p.Controls["b"] != "space Fire" || p.Controls["lstick_right"] != "joy_right" || len(p.Wheel) != 1 {
		t.Errorf("pad 1 = %+v", p)
	}

	// The effective manifest (§8.3) is re-serialized; an empty pad must
	// survive it, or the second port's block would vanish from PADMAP.DBP.
	data, err := toml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(data, "g")
	if err != nil {
		t.Fatalf("re-parse: %v\n%s", err, data)
	}
	if !reflect.DeepEqual(again.Input, m.Input) {
		t.Errorf("round trip changed [[input.pad]]:\n%s", data)
	}
}

func TestMachineYMLLines(t *testing.T) {
	m, err := Parse([]byte(`format = 1
[machine]
volume_sb = 80
sound_midi = "SoundFont GeneralUser GS"
mem_ems = false
cpu_max_year = 1995
mem_size = 32768
sound_port = "220"
x-note = "ignored"
`), "g")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"cpu_max_year: 1995", "mem_size: 32768", "mem_ems: false", "sound_port: 220", "sound_midi: SoundFont GeneralUser GS", "volume_sb: 80"}
	if got := m.Machine.YMLLines(); !reflect.DeepEqual(got, want) {
		t.Errorf("YMLLines = %q, want %q", got, want)
	}
}

func TestParseInputValid(t *testing.T) {
	for _, in := range []string{
		"(wait:45000)RUNINPUTMARKER(leftalt:down)(f4)(leftalt:up)(wait:2000)(enter)",
		"(WAITMODECHANGE)(Enter)",
		"echo(space)HI>C:\\OUT.TXT(enter)",
		"((1)(delay:100)y",
	} {
		if _, err := Parse([]byte("format = 1\n[boot]\nos = \"a/Win98\"\ninput = '"+in+"'"), "g"); err != nil {
			t.Errorf("input %q: %v", in, err)
		}
	}
}

func TestIDsURLs(t *testing.T) {
	m, err := Parse([]byte("format = 1\n[ids]\nwikidata = \"Q389138\"\nmobygames = 695\npcgamingwiki = \"Betrayal_in_Antara\"\nigdb = \"betrayal-in-antara\"\n"), "g")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"Wikidata":     "https://www.wikidata.org/wiki/Q389138",
		"MobyGames":    "https://www.mobygames.com/game/695/",
		"PCGamingWiki": "https://www.pcgamingwiki.com/wiki/Betrayal_in_Antara",
		"IGDB":         "https://www.igdb.com/games/betrayal-in-antara",
	}
	if got := m.IDs.URLs(); !reflect.DeepEqual(got, want) {
		t.Errorf("URLs = %v", got)
	}
}

func TestMachineValueAndTemplate(t *testing.T) {
	for _, tt := range []struct {
		key, val string
		want     any
		ok       bool
	}{
		{"cpu_max_year", "1995", int64(1995), true},
		{"mem_ems", "false", false, true},
		{"sound_midi", "true", true, true},
		{"sound_midi", "SoundFont X", "SoundFont X", true},
		{"sound_card", "sb64", nil, false},
		{"run_path", `C:\G.EXE`, nil, false},
		{"mem_size", "1000", nil, false},
	} {
		v, err := MachineValue(tt.key, tt.val)
		if (err == nil) != tt.ok || tt.ok && v != tt.want {
			t.Errorf("MachineValue(%s, %s) = %v, %v", tt.key, tt.val, v, err)
		}
	}
	text := Template(TemplateOptions{Name: "G", Exec: `C:\G.EXE`, Input: "(waitmodechange)", Machine: Machine{"cpu_max_year": int64(1995), "mem_ems": false}, SettingsFrom: "a test"})
	m, err := Parse([]byte(text), "G")
	if err != nil {
		t.Fatalf("template: %v\n%s", err, text)
	}
	if m.Boot.Input != "(waitmodechange)" || m.Machine["cpu_max_year"] != int64(1995) || m.Machine["mem_ems"] != false {
		t.Errorf("parsed back: input %q, machine %v", m.Boot.Input, m.Machine)
	}
}

func TestCheckName(t *testing.T) {
	tests := []struct {
		name    string
		wantErr string // "" = valid
	}{
		{"Example Game", ""},
		{"Example Game (Disc 1) [v1.1]", ""},
		{"Café", ""},
		{"CONSOLE", ""},
		{"COM0", ""},
		{"", "must not be empty"},
		{"   ", "must not be empty"},
		{"../out/cli/victim", `must not contain '/'`},
		{`C:\Users\Public\pwned`, `must not contain ':'`},
		{`\\192.0.2.1\share\pwned`, `must not contain '\\'`},
		{"..", `must not start with '.'`},
		{".hidden", `must not start with '.'`},
		{" lead", `must not start with ' '`},
		{"trail.", `must not end with '.'`},
		{"trail ", `must not end with ' '`},
		{"a?b", `must not contain '?'`},
		{"a\r\nb", "must not contain control characters"},
		{"a\x1b[2Jb", "must not contain control characters"},
		{"NUL", "must not be a device name"},
		{"nul.txt", "must not be a device name"},
		{"Com1", "must not be a device name"},
		{"LPT9.dosz", "must not be a device name"},
		{"conin$", "must not be a device name"},
		{strings.Repeat("x", MaxNameLength), ""},
		{strings.Repeat("x", MaxNameLength+1), "must be at most 200 characters"},
		{"bad\xffutf8", "must be UTF-8"},
	}
	for _, tt := range tests {
		err := CheckName(tt.name)
		switch {
		case tt.wantErr == "" && err != nil:
			t.Errorf("CheckName(%q) = %v, want nil", tt.name, err)
		case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
			t.Errorf("CheckName(%q) = %v, want %q", tt.name, err, tt.wantErr)
		}
	}
	if _, err := Parse([]byte("format = 1\nname = '../evil'"), "x"); err == nil || !strings.Contains(err.Error(), "name: must not contain") {
		t.Errorf("Parse with name '../evil' = %v", err)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		`Star Wars: Yoda / "Stories"?`: "Star Wars Yoda  Stories",
		"../escaped":                   "escaped",
		"trail. ":                      "trail",
		"NUL":                          "NUL_",
		"com1.txt":                     "com1_.txt",
		"a\x1b[2Jb":                    "a[2Jb",
	} {
		got := SafeName(in)
		if got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
		if err := CheckName(got); err != nil {
			t.Errorf("SafeName(%q) = %q: %v", in, got, err)
		}
	}
}

// A manifest over MaxSize is refused, whatever its ZIP header says: one
// inflating to 2 GB once cost info 7 GB.
func TestReadZipCapsSize(t *testing.T) {
	big := "format = 1\n#" + strings.Repeat("x", MaxSize) + "\n"
	tests := []struct {
		name    string
		body    string
		lie     bool // header claims a small size
		wantErr bool
	}{
		{"small", "format = 1\n", false, false},
		{"exactly MaxSize", "format = 1\n#" + strings.Repeat("x", MaxSize-13) + "\n", false, false},
		{"too big", big, false, true},
		{"too big, header lies", big, true, true},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(FileName)
		w.Write([]byte(tt.body))
		zw.Close()
		raw := buf.Bytes()
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		f := zr.File[0]
		if tt.lie {
			f.UncompressedSize64 = 100
		}
		data, err := ReadZip(f)
		if (err != nil) != tt.wantErr {
			t.Errorf("%s: err = %v", tt.name, err)
		}
		if err == nil && len(data) != len(tt.body) {
			t.Errorf("%s: read %d bytes, want %d", tt.name, len(data), len(tt.body))
		}
	}
}

// A leading byte order mark is ignored (§5.1): Notepad's "UTF-8 with BOM"
// was refused as "invalid character at start of key".
func TestParseBOM(t *testing.T) {
	m, err := Parse([]byte("\xEF\xBB\xBFformat = 1\nname = 'Example Game'\n"), "x")
	if err != nil || m.Name != "Example Game" {
		t.Fatalf("%v, %v", m, err)
	}
	out, err := SetExec([]byte("\xEF\xBB\xBFformat = 1\n[boot]\nexec = 'C:\\A.EXE'\n"), `C:\B.EXE`)
	if err != nil || !strings.Contains(string(out), `B.EXE`) || strings.Contains(string(out), "A.EXE") {
		t.Fatalf("SetExec: %q, %v", out, err)
	}
}
