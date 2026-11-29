package wikidata

import "testing"

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Ultimate Doom, The":             "ultimatedoom",
		"The Ultimate Doom":              "ultimatedoom",
		"Betrayal in Antara":             "betrayalinantara",
		"Witchaven II: Blood Vengeance":  "witchaveniibloodvengeance",
		"Witchaven II - Blood Vengeance": "witchaveniibloodvengeance",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestFind runs against the built-in snapshot, when there is one.
func TestFind(t *testing.T) {
	if !Loaded() {
		t.Skip("no snapshot built in (make wikidata)")
	}
	gs := Find("Betrayal in Antara", 0)
	if len(gs) != 1 || gs[0].IDs.MobyGames != 695 || gs[0].IDs.PCGamingWiki != "Betrayal_in_Antara" {
		t.Errorf("Find = %+v", gs)
	}
}
