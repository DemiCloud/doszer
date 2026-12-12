package corkinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveStart finds the file a manifest's [meta] start names in the
// replayed tree at root, matching each path element with ASCII case folding
// (A-Z to a-z). Cork's rule: `to` keeps the manifest's case, DOS and Win9x
// paths are case-insensitive, folding is ASCII only. Cork states no rule
// tying start to a file's `to`, so start may differ in case from the tree,
// and doszer start, which is case-sensitive, needs the tree's own spelling.
// Returns the slash-separated path as the tree spells it. Two entries that
// fold together are an error.
func ResolveStart(root, start string) (string, error) {
	var out []string
	dir := root
	parts := strings.Split(strings.Trim(filepath.ToSlash(start), "/"), "/")
	for i, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("start %q: not a path inside the game", start)
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return "", err
		}
		last := i == len(parts)-1
		found := ""
		for _, e := range ents {
			if foldASCII(e.Name()) != foldASCII(p) || e.IsDir() == last {
				continue
			}
			if found != "" {
				return "", fmt.Errorf("start %q: %q and %q differ only in case", start, found, e.Name())
			}
			found = e.Name()
		}
		if found == "" {
			return "", fmt.Errorf("start %q: no such file in the installed tree (%s)", start, p)
		}
		out = append(out, found)
		dir = filepath.Join(dir, found)
	}
	return strings.Join(out, "/"), nil
}

// foldASCII lower-cases A-Z only, as Cork does (no Unicode folding).
func foldASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
