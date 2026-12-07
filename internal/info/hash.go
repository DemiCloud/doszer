package info

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// ContentHash is the content hash of the archive at p (Report.Content),
// from the hash cache when its state is cached, else computed and cached.
// It reads no more than ReadWith does for it.
func ContentHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	key := Fingerprint(fi, zr)
	if c, ok := loadHashes(key); ok {
		return c.Content, nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, fi.Size())); err != nil {
		return "", err
	}
	content, err := contentHash(zr.File)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	storeHashes(key, cachedHashes{hex.EncodeToString(h.Sum(nil)), content})
	return content, nil
}
