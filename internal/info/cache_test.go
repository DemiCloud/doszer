package info

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DemiCloud/doszer/internal/puredos"
)

// TestMain keeps the tests' hash cache out of the user's.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "doszer-info-cache-")
	if err != nil {
		panic(err)
	}
	cacheDir = func() (string, error) { return dir, nil }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestHashCache(t *testing.T) {
	dir := t.TempDir()
	defer func(f func() (string, error)) { cacheDir = f }(cacheDir)
	cacheDir = func() (string, error) { return filepath.Join(dir, "cache"), nil }
	p := filepath.Join(dir, "game.dosz")
	write := func(content string, when time.Time) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("GAME.TXT")
		w.Write([]byte(content))
		zw.Close()
		os.WriteFile(p, buf.Bytes(), 0o644)
		os.Chtimes(p, when, when)
	}
	sum := func() string {
		b, _ := os.ReadFile(p)
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	cached := func() int {
		es, _ := os.ReadDir(filepath.Join(dir, "cache"))
		return len(es)
	}
	when := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

	write("one", when)
	r, err := Read(p)
	if err != nil || r.SHA256 != sum() || cached() != 1 {
		t.Fatalf("first read: %v, sha %s, %d cached", err, r.SHA256, cached())
	}
	// Read again: the cached hashes, not another pass (a planted value
	// shows which).
	es, _ := os.ReadDir(filepath.Join(dir, "cache"))
	key := es[0].Name()[:len(es[0].Name())-len(".json")]
	planted := cachedHashes{SHA256: hex.EncodeToString(make([]byte, 32)), Content: r.Content}
	storeHashes(key, planted)
	if r, _ := Read(p); r.SHA256 != planted.SHA256 {
		t.Errorf("second read didn't use the cache: %s", r.SHA256)
	}

	// Repacked with other content, same time and size: a new entry.
	write("two", when)
	if r, _ := Read(p); r.SHA256 != sum() {
		t.Errorf("changed archive read stale hashes: %s, want %s", r.SHA256, sum())
	}
	// The same bytes touched: read again, still right.
	write("two", when.Add(time.Hour))
	if r, _ := Read(p); r.SHA256 != sum() || cached() != 3 {
		t.Errorf("touched archive: %s, %d cached", r.SHA256, cached())
	}
}

// TestReadWithPureDOS: an archive without a disc is named by the Pure
// DOS DAT set its files match; ReadWith(nil) and Read leave it unnamed.
func TestReadWithPureDOS(t *testing.T) {
	p := filepath.Join(t.TempDir(), "game.dosz")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("GAME/GAME.EXE")
	w.Write([]byte("MZ game"))
	zw.Close()
	os.WriteFile(p, buf.Bytes(), 0o644)
	dat, err := puredos.Parse(strings.NewReader(fmt.Sprintf(`<datafile><header><name>Pure DOS DAT</name></header>
<game name="Example Game (1993) (Example Soft).dosz"><rom name="GAME.EXE" size="7" crc="%08x"/></game></datafile>`, crc32.ChecksumIEEE([]byte("MZ game")))))
	if err != nil {
		t.Fatal(err)
	}
	r, err := ReadWith(p, dat)
	if err != nil || r.PureDOS == nil || r.PureDOS.Name != "Example Game (1993) (Example Soft)" || r.Data().PureDOS == "" {
		t.Fatalf("ReadWith: %v, %+v", err, r.PureDOS)
	}
	if r, _ := Read(p); r.PureDOS != nil {
		t.Error("Read matched without a DAT")
	}
}
