package info

import (
	"path/filepath"
	"testing"
)

func TestContentHash(t *testing.T) {
	defer func(f func() (string, error)) { cacheDir = f }(cacheDir)
	cacheDir = func() (string, error) { return filepath.Join(t.TempDir(), "cache"), nil }

	files := map[string][]byte{"A.TXT": []byte("a"), "SUB/B.TXT": []byte("b")}
	build := func(manifest string, files map[string][]byte) string {
		p := filepath.Join(t.TempDir(), "Game.dosz")
		buildArchive(t, p, manifest, files)
		return p
	}
	hash := func(p string) string {
		t.Helper()
		h, err := ContentHash(p)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := hash(build("format = 1\nname = \"One\"\n", files))
	if len(base) != 64 {
		t.Fatalf("hash %q, want 64 hex digits", base)
	}
	edited := map[string][]byte{"A.TXT": []byte("changed"), "SUB/B.TXT": []byte("b")}
	added := map[string][]byte{"A.TXT": []byte("a"), "SUB/B.TXT": []byte("b"), "C.TXT": []byte("c")}
	for _, tc := range []struct {
		name     string
		manifest string
		files    map[string][]byte
		same     bool
	}{
		{"manifest edit", "format = 1\nname = \"Two\"\n", files, true},
		{"file edit", "format = 1\nname = \"One\"\n", edited, false},
		{"file added", "format = 1\nname = \"One\"\n", added, false},
	} {
		if got := hash(build(tc.manifest, tc.files)); (got == base) != tc.same {
			t.Errorf("%s: same hash %v, want %v", tc.name, got == base, tc.same)
		}
	}

	// The value is the one Read reports, cached or not.
	p := build("format = 1\nname = \"One\"\n", files)
	r, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := hash(p); got != r.Content || got != base {
		t.Errorf("ContentHash %s, Read %s, want %s", got, r.Content, base)
	}
}
