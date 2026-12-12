package iso9660

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Label returns the Primary Volume Descriptor's volume identifier with
// trailing spaces trimmed, case kept.
func (img *Image) Label() string { return img.label }

// Identity returns the media identity of the disc, as Cork's install
// manifest defines it ("Media identity" in docs/install.md of the Cork
// project): "sha256:" and the hex SHA-256 over "cork-media-v1\n", the
// label and "\n", then one "<path>\0<size>\0<crc32>\n" line per file. The
// listing is the plain ISO 9660 tree (Joliet and Rock Ridge are ignored),
// files only, paths lowercased (ASCII) with "/" between directories and no
// leading slash, sorted bytewise; size is decimal, CRC-32 (IEEE) is eight
// lowercase hex digits. File contents are read once, so a damaged image
// fails here rather than yielding another identity.
func (img *Image) Identity() (string, error) {
	type line struct{ path, text string }
	var lines []line
	err := img.Walk(img.Root(), func(p string, e Entry, _ []Entry) error {
		if e.IsDir {
			return nil
		}
		r, err := img.OpenFile(e)
		if err != nil {
			return err
		}
		h := crc32.NewIEEE()
		n, err := io.Copy(h, r)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if n != int64(e.Size) {
			return fmt.Errorf("%s: read %d of %d bytes", p, n, e.Size)
		}
		fp := foldASCII(p)
		lines = append(lines, line{fp, fmt.Sprintf("%s\x00%s\x00%08x\n", fp, strconv.FormatUint(uint64(e.Size), 10), h.Sum32())})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].path < lines[j].path })
	h := sha256.New()
	io.WriteString(h, "cork-media-v1\n"+img.label+"\n")
	for _, l := range lines {
		io.WriteString(h, l.text)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// foldASCII lowercases A-Z only: the fold the manifest format uses.
func foldASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// CheckIdentity reports an error unless the disc's media identity is want
// (the "sha256:..." form Identity returns, compared without regard to case).
func (img *Image) CheckIdentity(want string) error {
	got, err := img.Identity()
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("disc %q is not the expected media: identity %s, want %s", img.label, got, want)
	}
	return nil
}
