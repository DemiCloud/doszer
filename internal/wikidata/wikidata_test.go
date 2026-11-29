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

func TestSearch(t *testing.T) {
	if !Loaded() {
		t.Skip("no snapshot built in (make wikidata)")
	}
	gs := Search("Vinyl Goddess", 10)
	if len(gs) == 0 || gs[0].Label != "Vinyl Goddess from Mars" || gs[0].IDs.MobyGames != 1381 {
		t.Errorf("Search = %+v", gs)
	}
	if gs := Search("betrayal in antara", 10); len(gs) == 0 || gs[0].IDs.Wikidata != "Q389138" {
		t.Errorf("exact title not first: %+v", gs)
	}
	if Search("", 10) != nil || len(Search("zzzzqqq", 10)) != 0 {
		t.Error("empty or nonsense query found games")
	}
}
