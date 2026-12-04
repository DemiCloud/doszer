package imports

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/DemiCloud/doszer/internal/info"
)

// The import cache: a Report is kept in the user cache directory, one
// small file per archive state, keyed by info.Fingerprint (size, mtime,
// central directory), so reading every program in an archive happens once
// per state of it. It is derived data, not part of the archive or its
// manifest; a stale entry is never used because any change to the archive
// changes the key.

// cacheVersion changes when Report or its parsing does, dropping old entries.
const cacheVersion = "1"

// cacheDir is where the cache is kept; tests point it elsewhere.
var cacheDir = func() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "doszer", "imports"), nil
}

// ScanCached is Scan with the result kept for the archive's state. It
// reports whether the result came from the cache. A cache that can't be
// read or written is no error.
func ScanCached(zipPath string) (*Report, bool, error) {
	return cached(zipPath, "", Scan)
}

// ProvidedCached is Provided with the result kept for the archive's state,
// as ScanCached keeps a Report.
func ProvidedCached(zipPath string) (map[string]*Exports, bool, error) {
	return cached(zipPath, "x", Provided)
}

// cached returns build(zipPath), kept under key kind and the archive's
// state.
func cached[T any](zipPath, kind string, build func(string) (T, error)) (T, bool, error) {
	var zero T
	fi, err := os.Stat(zipPath)
	if err != nil {
		return zero, false, err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return zero, false, err
	}
	key := kind + cacheVersion + "-" + info.Fingerprint(fi, &zr.Reader)
	zr.Close()
	dir, derr := cacheDir()
	if derr == nil {
		if data, err := os.ReadFile(filepath.Join(dir, key+".json")); err == nil {
			var r T
			if json.Unmarshal(data, &r) == nil {
				return r, true, nil
			}
		}
	}
	r, err := build(zipPath)
	if err != nil {
		return zero, false, err
	}
	if derr == nil && os.MkdirAll(dir, 0o755) == nil {
		data, _ := json.Marshal(r)
		if tmp, err := os.CreateTemp(dir, ".tmp-*"); err == nil {
			_, werr := tmp.Write(data)
			if cerr := tmp.Close(); werr == nil && cerr == nil && os.Rename(tmp.Name(), filepath.Join(dir, key+".json")) == nil {
				return r, false, nil
			}
			os.Remove(tmp.Name())
		}
	}
	return r, false, nil
}
