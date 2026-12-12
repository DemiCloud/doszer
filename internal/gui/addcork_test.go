package gui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAddGameCorkNext(t *testing.T) {
	m := filepath.Join(t.TempDir(), "m.toml")
	toml := `schema_version = 1

[[media]]
disc = 1
label = "EXAMPLE"
identity = "sha256:` + "0000000000000000000000000000000000000000000000000000000000000000" + `"

[source]
extractor = "loose"
archive = "."

[[file]]
from = "a.dat"
to = "Game/A.DAT"
size = 1
sha256 = "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb"

[[ini]]
file = "game/game.ini"
section = "Video"
key = "Mode"
value = "${resolution}"

[placeholder.resolution]
description = "Screen mode"
default = "640x480"

[meta]
title = "Example Game"
`
	if err := os.WriteFile(m, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	g := &addGame{useCork: true, dests: []string{"roms"}}
	g.cork.set(m)
	a.add = g
	a.addGameCorkNext()
	if g.page != 4 || g.name.text != "Example Game" || len(g.corkPh) != 1 || g.corkPh[0].val.text != "640x480" {
		t.Errorf("page %d, name %q, placeholders %v, message %q", g.page, g.name.text, g.corkPh, a.message)
	}

	g.cork.set(filepath.Join(t.TempDir(), "none.toml"))
	g.page = 0
	a.addGameCorkNext()
	if g.page != 0 || !a.msgErr {
		t.Errorf("a missing manifest went on: page %d", g.page)
	}
}
