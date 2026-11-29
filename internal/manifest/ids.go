package manifest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// IDs is [ids] (spec §5.13): the game's identifiers in outside databases.
type IDs struct {
	Wikidata     string `toml:"wikidata,omitempty" json:"wikidata,omitempty" yaml:"wikidata,omitempty"`
	MobyGames    int    `toml:"mobygames,omitempty" json:"mobygames,omitempty" yaml:"mobygames,omitempty"`
	PCGamingWiki string `toml:"pcgamingwiki,omitempty" json:"pcgamingwiki,omitempty" yaml:"pcgamingwiki,omitempty"`
	IGDB         string `toml:"igdb,omitempty" json:"igdb,omitempty" yaml:"igdb,omitempty"`
}

var (
	wikidataID = regexp.MustCompile(`^Q[0-9]+$`)
	igdbSlug   = regexp.MustCompile(`^[a-z0-9-]+$`)
)

// validate checks [ids] (§11).
func (ids IDs) validate() []error {
	var errs []error
	if ids.Wikidata != "" && !wikidataID.MatchString(ids.Wikidata) {
		errs = append(errs, fmt.Errorf(`ids.wikidata: must be Q and digits, e.g. "Q389138"`))
	}
	if ids.MobyGames < 0 {
		errs = append(errs, fmt.Errorf("ids.mobygames: must be at least 1"))
	}
	if s := ids.PCGamingWiki; s != "" && (strings.ContainsAny(s, " \t") || strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0) {
		errs = append(errs, fmt.Errorf("ids.pcgamingwiki: must not contain spaces or control characters (a page name, _ for spaces)"))
	}
	if ids.IGDB != "" && !igdbSlug.MatchString(ids.IGDB) {
		errs = append(errs, fmt.Errorf("ids.igdb: must be lower-case letters, digits and -"))
	}
	return errs
}

// Validate checks the IDs as §11 does [ids], nil if they're well formed.
func (ids IDs) Validate() error {
	if errs := ids.validate(); len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// URLs are the game's pages, by site, for the IDs set.
func (ids IDs) URLs() map[string]string {
	u := map[string]string{}
	if ids.Wikidata != "" {
		u["Wikidata"] = "https://www.wikidata.org/wiki/" + ids.Wikidata
	}
	if ids.MobyGames > 0 {
		u["MobyGames"] = "https://www.mobygames.com/game/" + strconv.Itoa(ids.MobyGames) + "/"
	}
	if ids.PCGamingWiki != "" {
		u["PCGamingWiki"] = "https://www.pcgamingwiki.com/wiki/" + ids.PCGamingWiki
	}
	if ids.IGDB != "" {
		u["IGDB"] = "https://www.igdb.com/games/" + ids.IGDB
	}
	return u
}
