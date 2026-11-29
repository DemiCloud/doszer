// Package wikidata looks games up in a Wikidata snapshot (CC0) built in at
// make time (`make wikidata`, internal/wikidata/gen): DOS, Windows 3.x and
// early Windows games with their MobyGames, PCGamingWiki and IGDB IDs, for
// init to fill in [ids] (spec §5.13). A title alone is ambiguous: Find
// returns every game of that name, and only one match is used.
package wikidata

import (
	"bufio"
	"compress/gzip"
	"embed"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/DemiCloud/doszer/internal/manifest"
)

// The snapshot, gitignored; the MANIFEST placeholder keeps the directory
// for go:embed.
//
//go:embed data
var embedded embed.FS

// Game is one snapshot row.
type Game struct {
	Label string
	Year  int // first release, 0 if unknown
	IDs   manifest.IDs
}

var (
	once  sync.Once
	games map[string][]Game // by normalized title
)

func load() {
	games = map[string][]Game{}
	f, err := embedded.Open("data/games.tsv.gz")
	if err != nil {
		return // not built in: no lookups
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return
	}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		c := strings.Split(line, "\t")
		if len(c) < 6 {
			continue
		}
		g := Game{Label: c[1], IDs: manifest.IDs{Wikidata: c[0], PCGamingWiki: c[4], IGDB: c[5]}}
		g.Year, _ = strconv.Atoi(c[2])
		g.IDs.MobyGames, _ = strconv.Atoi(c[3])
		if g.IDs.Validate() != nil {
			continue
		}
		k := Normalize(g.Label)
		games[k] = append(games[k], g)
	}
}

// Normalize is a title as Find compares it: lower case, letters and
// digits only, a leading "The" dropped and a trailing ", The" too
// ("Ultimate Doom, The" is "The Ultimate Doom").
func Normalize(title string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	t = strings.TrimSuffix(t, ", the")
	t = strings.TrimPrefix(t, "the ")
	var b strings.Builder
	for _, r := range t {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Find returns the games titled title (Normalize), those released in year
// first when year isn't 0.
func Find(title string, year int) []Game {
	once.Do(load)
	all := games[Normalize(title)]
	if year == 0 {
		return all
	}
	var same []Game
	for _, g := range all {
		if g.Year == year {
			same = append(same, g)
		}
	}
	if len(same) > 0 {
		return same
	}
	return all
}

// Loaded reports whether a snapshot is built in.
func Loaded() bool {
	once.Do(load)
	return len(games) > 0
}

// words are a title's words for Search: lower case, letters and digits.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// Search returns at most limit games whose title has every word of query
// at the start of one of its words ("vinyl goddess" finds Vinyl Goddess
// from Mars): an exact title first, then the shortest, then by title.
func Search(query string, limit int) []Game {
	once.Do(load)
	q := words(query)
	if len(q) == 0 {
		return nil
	}
	exact := Normalize(query)
	type hit struct {
		g     Game
		exact bool
		extra int
	}
	var hits []hit
	for k, gs := range games {
		for _, g := range gs {
			tw := words(g.Label)
			all := true
			for _, w := range q {
				found := false
				for _, t := range tw {
					if strings.HasPrefix(t, w) {
						found = true
						break
					}
				}
				if !found {
					all = false
					break
				}
			}
			if all {
				hits = append(hits, hit{g, k == exact, len(tw) - len(q)})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.exact != b.exact {
			return a.exact
		}
		if a.extra != b.extra {
			return a.extra < b.extra
		}
		return a.g.Label < b.g.Label
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Game, len(hits))
	for i, h := range hits {
		out[i] = h.g
	}
	return out
}
