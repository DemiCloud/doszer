package w9xreg

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestParseReg(t *testing.T) {
	long := bytes.Repeat([]byte{0xab}, 40)
	groups := []Group{
		{Root: "HKEY_CURRENT_USER", Entries: []Entry{
			{Key: `Control Panel\Colors`},
			{Key: `Control Panel\Colors`, Value: &Value{Name: "Background", Type: TypeSZ, Data: []byte("0 0 0\x00")}},
			{Key: `Software\Game`},
			{Key: `Software\Game`, Value: &Value{Type: TypeSZ, Data: []byte(`C:\GAME "x"` + "\x00")}},
			{Key: `Software\Game`, Value: &Value{Name: "N", Type: TypeDWORD, Data: []byte{1, 0, 0, 0}}},
			{Key: `Software\Game`, Value: &Value{Name: "Long", Type: TypeBinary, Data: long}},
			{Key: `Software\Game`, Value: &Value{Name: "Multi", Type: TypeMultiSZ, Data: []byte("a\x00b\x00\x00")}},
		}},
		{Root: "HKEY_LOCAL_MACHINE", Entries: []Entry{{Key: `Software\Game`}}},
	}
	var b bytes.Buffer
	WriteReg(&b, groups...)
	got, err := ParseReg(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, groups) {
		t.Errorf("round trip:\n%s\ngot %+v", b.String(), got)
	}

	for _, bad := range []string{
		"Windows Registry Editor Version 5.00\r\n",
		"REGEDIT4\r\n\r\n[-HKEY_CURRENT_USER\\x]\r\n",
		"REGEDIT4\r\n\r\n[HKEY_CURRENT_USER\\x]\r\n\"a\"=-\r\n",
		"REGEDIT4\r\n\"a\"=\"b\"\r\n",
		"REGEDIT4\r\n\r\n[HKEY_CURRENT_USER\\x]\r\n\"a\"=\"b\r\n",
	} {
		if _, err := ParseReg([]byte(bad)); err == nil {
			t.Errorf("ParseReg(%q) succeeded", bad)
		}
	}
}

func TestLookup(t *testing.T) {
	root := &Key{Subkeys: []*Key{{Name: ".DEFAULT", Subkeys: []*Key{{Name: "Control Panel", Subkeys: []*Key{
		{Name: "Colors", Values: []Value{{Name: "Background", Type: TypeSZ, Data: []byte("0 0 0\x00")}}}}}}}}}
	if v := root.Lookup(`.default\control panel\COLORS`, "background"); v == nil || !strings.HasPrefix(string(v.Data), "0 0 0") {
		t.Errorf("Lookup = %v", v)
	}
	if v := root.Lookup(`.DEFAULT\Control Panel\Desktop`, "Wallpaper"); v != nil {
		t.Errorf("Lookup of a missing key = %v", v)
	}
}
