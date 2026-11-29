// Command gen fetches the Wikidata snapshot internal/wikidata embeds: DOS,
// Windows 3.x and early Windows games with a MobyGames ID, their English
// label, first release year and MobyGames, PCGamingWiki and IGDB IDs, as
// a gzipped TSV sorted by item. Wikidata's data is CC0.
//
// Usage: go run ./internal/wikidata/gen OUTPUT.tsv.gz
package main

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// queries: Windows separately, limited to games released by 2001; one
// query with plain Windows among the platforms times out.
var queries = []string{`
SELECT ?item ?label (MIN(YEAR(?date)) AS ?year) (SAMPLE(?moby) AS ?m) (SAMPLE(?pcgw) AS ?p) (SAMPLE(?igdb) AS ?i) WHERE {
  VALUES ?platform { wd:Q170434 wd:Q47604 wd:Q737508 }
  ?item wdt:P400 ?platform ; wdt:P11688 ?moby .
  OPTIONAL { ?item wdt:P577 ?date }
  OPTIONAL { ?item wdt:P6337 ?pcgw }
  OPTIONAL { ?item wdt:P5794 ?igdb }
  ?item rdfs:label ?label . FILTER(LANG(?label) = "en")
} GROUP BY ?item ?label`, `
SELECT ?item ?label (MIN(YEAR(?date)) AS ?year) (SAMPLE(?moby) AS ?m) (SAMPLE(?pcgw) AS ?p) (SAMPLE(?igdb) AS ?i) WHERE {
  ?item wdt:P400 wd:Q1406 ; wdt:P11688 ?moby ; wdt:P577 ?date .
  FILTER(YEAR(?date) <= 2001)
  OPTIONAL { ?item wdt:P6337 ?pcgw }
  OPTIONAL { ?item wdt:P5794 ?igdb }
  ?item rdfs:label ?label . FILTER(LANG(?label) = "en")
} GROUP BY ?item ?label`}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gen OUTPUT.tsv.gz")
		os.Exit(2)
	}
	rows := map[string][]string{}
	client := &http.Client{Timeout: 3 * time.Minute}
	for _, q := range queries {
		req, _ := http.NewRequest("GET", "https://query.wikidata.org/sparql?query="+url.QueryEscape(q), nil)
		req.Header.Set("Accept", "text/tab-separated-values")
		req.Header.Set("User-Agent", "doszer (https://github.com/DemiCloud/doszer) snapshot generator")
		resp, err := client.Do(req)
		if err != nil {
			fail(err)
		}
		if resp.StatusCode != http.StatusOK {
			fail(fmt.Errorf("query: %s", resp.Status))
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			fail(err)
		}
		lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
		for _, line := range lines[1:] {
			rec := strings.Split(line, "\t")
			if len(rec) < 6 {
				continue
			}
			q := strings.TrimSuffix(strings.TrimPrefix(rec[0], "<http://www.wikidata.org/entity/"), ">")
			label := strings.TrimSuffix(strings.TrimPrefix(rec[1], `"`), `"@en`)
			if strings.ContainsAny(label, "\t\n") {
				continue
			}
			rows[q] = []string{q, label, rec[2], unquote(rec[3]), unquote(rec[4]), unquote(rec[5])}
		}
	}
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	f, err := os.Create(os.Args[1])
	if err != nil {
		fail(err)
	}
	zw, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	fmt.Fprintf(zw, "# Wikidata (CC0) %s: item, label, year, MobyGames, PCGamingWiki, IGDB\n", time.Now().UTC().Format("2006-01-02"))
	for _, k := range keys {
		io.WriteString(zw, strings.Join(rows[k], "\t")+"\n")
	}
	if err := zw.Close(); err != nil {
		fail(err)
	}
	if err := f.Close(); err != nil {
		fail(err)
	}
	fmt.Printf("%d games\n", len(keys))
}

func unquote(s string) string { return strings.Trim(s, `"`) }

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen:", err)
	os.Exit(1)
}
