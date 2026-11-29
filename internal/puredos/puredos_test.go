package puredos

import (
	"archive/zip"
	"bytes"
	"reflect"
	"strings"
	"testing"
)

const dat = `<?xml version="1.0"?>
<!DOCTYPE datafile PUBLIC "-//Logiqx//DTD ROM Management Datafile//EN" "http://www.logiqx.com/Dats/datafile.dtd">
<datafile>
	<header><name>Pure DOS DAT</name><version>2024-07-04 00-00-00</version></header>
	<game name="Example Game (1993) (Example Soft) (Shareware).dosz">
		<description>Example Game</description><year>1993</year><developer>Example Soft</developer>
		<rom name="GAME.EXE" size="100" crc="0000000a"/>
		<rom name="GAME.DAT" size="200" crc="0000000b"/>
	</game>
	<game name="Example Game (1993) (Example Soft).dosz">
		<description>Example Game</description><year>1993</year><developer>Example Soft</developer>
		<rom name="GAME.EXE" size="100" crc="0000000a"/>
		<rom name="GAME.DAT" size="200" crc="0000000b"/>
		<rom name="DATA/LEVELS.DAT" size="300" crc="0000000c"/>
		<rom name="EMPTY.TXT" size="0" crc="00000000"/>
	</game>
</datafile>`

func TestMatch(t *testing.T) {
	db, err := Parse(strings.NewReader(dat))
	if err != nil {
		t.Fatal(err)
	}
	if len(db.Games) != 2 || db.Version != "2024-07-04 00-00-00" {
		t.Fatalf("%d games, version %q", len(db.Games), db.Version)
	}
	exe, gdat, levels := Entry{"GAME/GAME.EXE", 100, 0xa}, Entry{"GAME/game.dat", 200, 0xb}, Entry{"GAME/DATA/LEVELS.DAT", 300, 0xc}
	extra := []Entry{{"DOSZ.TOML", 50, 0x1}, {"AUTOBOOT.DBP", 10, 0x2}, {"GAME/", 0, 0}}
	for _, tt := range []struct {
		name    string
		entries []Entry
		want    string
	}{
		{"full set in a folder, with doszer's files", append([]Entry{exe, gdat, levels}, extra...), "Example Game (1993) (Example Soft)"},
		{"the smaller set only", []Entry{exe, gdat}, "Example Game (1993) (Example Soft) (Shareware)"},
		{"a file missing", []Entry{exe}, ""},
		{"a CRC that differs", []Entry{exe, {"GAME/GAME.DAT", 200, 0xff}}, ""},
		{"a size that differs", []Entry{exe, {"GAME/GAME.DAT", 201, 0xb}}, ""},
		{"nothing", nil, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			if g := db.Match(tt.entries); g != nil {
				got = g.Name
			}
			if got != tt.want {
				t.Errorf("Match = %q, want %q", got, tt.want)
			}
		})
	}
	if (*DB)(nil).Match([]Entry{exe}) != nil {
		t.Error("a nil DB matched")
	}
}

func TestDOSCSettings(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("DOS.YML")
	w.Write([]byte("cpu_max_year: 1995\r\nrun_path: C:\\DOOM.EXE\r\n# a comment\r\nrun_input: (WAITMODECHANGE) # skip\r\n"))
	w, _ = zw.Create("[Setup Program]/DOS.YML")
	w.Write([]byte("run_path: C:\\SETUP.EXE\r\n"))
	zw.Close()
	got, err := DOSCSettings(buf.Bytes())
	want := [][2]string{{"cpu_max_year", "1995"}, {"run_path", `C:\DOOM.EXE`}, {"run_input", "(WAITMODECHANGE)"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("DOSCSettings = %q, %v", got, err)
	}
}
