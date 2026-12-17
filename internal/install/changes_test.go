package install

import (
	"testing"
	"testing/fstest"
)

// The ready flag a waiting step leaves on C: is the session's, not the
// installer's: it must not appear as a change.
func TestDiffIgnoresReadyFlag(t *testing.T) {
	before := fstest.MapFS{"A.TXT": {Data: []byte("a")}}
	after := fstest.MapFS{
		"A.TXT":      {Data: []byte("a")},
		"dzrdy.tmp":  {Data: []byte("\r\n")},
		"GAME/G.EXE": {Data: []byte("g")},
	}
	got, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "GAME/G.EXE" || got[0].Kind != Added {
		t.Fatalf("Diff = %+v, want only GAME/G.EXE added", got)
	}
}
