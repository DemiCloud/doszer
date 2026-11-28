package info

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// The hash cache: Read's two full passes over an archive (its SHA-256,
// and the content hash, which decompresses every entry) are kept in the
// user cache directory, one small file per archive state, so an archive
// is read in full once, not every time the window's Info or lint looks
// at it. Everything else Read reports comes from the central directory
// and a few small entries, and the parent chain from the files beside
// the archive: those are read every time.
//
// An entry's name is a fingerprint of the archive as it is: its size and
// modification time, and its central directory - every entry's name,
// CRC-32, sizes, method, MS-DOS date and time, and offset - and comment.
// A repack or edit that changes anything changes it, so a stale entry is
// never used; a copy with a new modification time is read once again.

// cacheDir is where the hash cache is kept; tests point it elsewhere.
var cacheDir = func() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "doszer", "info"), nil
}

type cachedHashes struct {
	SHA256  string `json:"sha256"`
	Content string `json:"content"`
}

// fingerprint names an archive's state for the cache.
func fingerprint(fi os.FileInfo, zr *zip.Reader) string {
	h := sha256.New()
	var b [8]byte
	put := func(v uint64) {
		binary.LittleEndian.PutUint64(b[:], v)
		h.Write(b[:])
	}
	str := func(s string) {
		put(uint64(len(s)))
		h.Write([]byte(s))
	}
	put(uint64(fi.Size()))
	put(uint64(fi.ModTime().UnixNano()))
	str(zr.Comment)
	put(uint64(len(zr.File)))
	for _, e := range zr.File {
		str(e.Name)
		put(uint64(e.CRC32))
		put(e.CompressedSize64)
		put(e.UncompressedSize64)
		put(uint64(e.Method))
		put(uint64(e.ModifiedDate)<<16 | uint64(e.ModifiedTime))
		off, _ := e.DataOffset()
		put(uint64(off))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// loadHashes returns the cached hashes for key, if there are any.
func loadHashes(key string) (cachedHashes, bool) {
	dir, err := cacheDir()
	if err != nil {
		return cachedHashes{}, false
	}
	data, err := os.ReadFile(filepath.Join(dir, key+".json"))
	if err != nil {
		return cachedHashes{}, false
	}
	var c cachedHashes
	if json.Unmarshal(data, &c) != nil || len(c.SHA256) != 64 || len(c.Content) != 64 {
		return cachedHashes{}, false
	}
	return c, true
}

// storeHashes caches hashes under key. A cache that can't be written is
// no error: the next Read computes them again.
func storeHashes(key string, c cachedHashes) {
	dir, err := cacheDir()
	if err != nil || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	data, _ := json.Marshal(c)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil && cerr == nil {
		if os.Rename(tmp.Name(), filepath.Join(dir, key+".json")) == nil {
			return
		}
	}
	os.Remove(tmp.Name())
}
