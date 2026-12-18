// Package iso9660 reads ISO 9660 (ECMA-119) filesystems, enough to resolve
// and extract a path from a disc image's data track (spec §5.7). It parses
// leniently: some real-world images have directory records strict parsers
// reject.
package iso9660

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"time"
)

// sectorSize is the logical block size assumed throughout: 2048 bytes, the
// size of the data track's user data (spec §6.4), which is what doszer
// always reads this package from.
const sectorSize = 2048

// maxDirSize is the largest directory ReadDir reads: 16 MiB, room for
// hundreds of thousands of records, where a real one is a few sectors.
const maxDirSize = 16 << 20

// Entry is one file or directory in the filesystem.
type Entry struct {
	Name     string // a file's without its ";N" version or an empty extension's "."
	IsDir    bool
	LBA      uint32
	Size     uint32
	Modified time.Time // zero if the directory record's date is unset or invalid
}

// Image is an opened ISO 9660 filesystem.
type Image struct {
	r     io.ReaderAt
	root  Entry
	label string
}

// Open reads the volume descriptors from r and locates the root directory.
func Open(r io.ReaderAt) (*Image, error) {
	for lba := 16; ; lba++ {
		sector := make([]byte, sectorSize)
		if _, err := r.ReadAt(sector, int64(lba)*sectorSize); err != nil {
			return nil, fmt.Errorf("volume descriptor at sector %d: %w", lba, err)
		}
		if string(sector[1:6]) != "CD001" {
			return nil, fmt.Errorf("sector %d: not a CD001 volume descriptor", lba)
		}

		switch sector[0] {
		case 1: // Primary Volume Descriptor
			root, err := parseDirRecord(sector[156:190])
			if err != nil {
				return nil, fmt.Errorf("root directory record: %w", err)
			}
			label := strings.TrimRight(string(sector[40:72]), " ") // Volume Identifier (ECMA-119 §8.4.4)
			return &Image{r: r, root: root, label: label}, nil
		case 255: // Volume Descriptor Set Terminator
			return nil, fmt.Errorf("no Primary Volume Descriptor found")
		default:
			continue // Boot Record, Supplementary (Joliet), etc.: skip
		}
	}
}

// Root returns the filesystem's root directory entry.
func (img *Image) Root() Entry { return img.root }

// ReadDir lists a directory's entries, excluding "." and "..", and
// skipping, like a malformed record, one whose name couldn't be a path
// component (validName).
func (img *Image) ReadDir(dir Entry) ([]Entry, error) {
	if !dir.IsDir {
		return nil, fmt.Errorf("%s: not a directory", dir.Name)
	}

	// A directory's size is not trusted for allocation: capped, and its
	// extent's last byte read first, so one past the image's end fails
	// before anything is allocated for it.
	if dir.Size > maxDirSize {
		return nil, fmt.Errorf("%s: directory of %d bytes, more than %d", dir.Name, dir.Size, maxDirSize)
	}
	if dir.Size > 0 {
		if _, err := img.r.ReadAt(make([]byte, 1), int64(dir.LBA)*sectorSize+int64(dir.Size)-1); err != nil {
			return nil, fmt.Errorf("directory extent at LBA %d: %w", dir.LBA, err)
		}
	}
	data := make([]byte, dir.Size)
	if _, err := img.r.ReadAt(data, int64(dir.LBA)*sectorSize); err != nil {
		return nil, fmt.Errorf("directory extent at LBA %d: %w", dir.LBA, err)
	}

	var entries []Entry
	pos := 0
	for pos < len(data) {
		length := int(data[pos])
		if length == 0 {
			// Padding to the next sector boundary (common and valid).
			pos = ((pos / sectorSize) + 1) * sectorSize
			continue
		}
		if pos+length > len(data) {
			break // truncated record at the end of the extent: stop leniently
		}

		e, err := parseDirRecord(data[pos : pos+length])
		if err == nil && length > 25 && data[pos+25]&assocFlag != 0 {
			pos += length
			continue
		}
		if err != nil {
			pos += length
			continue // skip a malformed record rather than fail the whole read
		}
		if e.Name != "\x00" && e.Name != "\x01" && validName(e.Name) { // not "." or ".."
			entries = append(entries, e)
		}
		pos += length
	}

	return entries, nil
}

// Walk limits: a real disc has a few thousand entries, directories eight
// deep (ECMA-119 §6.8.2.1).
const (
	maxWalkEntries = 1 << 20
	maxWalkDepth   = 64
)

// Walk calls fn for every entry under dir, depth-first in directory
// order, with its "/"-separated path relative to dir and the listing of
// the directory it is in; a directory before its contents. Each directory
// extent is listed once in a walk, so a crafted image can't make it loop
// or fan out forever: a record pointing at one already listed (an
// ancestor, or a directory shared by two records) is skipped, the walk
// goes on, and the first such loop is returned at the end. More than a
// million entries, or directories 64 deep, stop it. An error from fn
// stops the walk and is returned.
func (img *Image) Walk(dir Entry, fn func(p string, e Entry, siblings []Entry) error) error {
	visited := map[uint32]bool{}
	entries := 0
	var loop error
	var walk func(dir Entry, prefix string, depth int) error
	walk = func(dir Entry, prefix string, depth int) error {
		if depth > maxWalkDepth {
			return fmt.Errorf("%s: directories more than %d deep", strings.TrimSuffix(prefix, "/"), maxWalkDepth)
		}
		if visited[dir.LBA] {
			if loop == nil {
				loop = fmt.Errorf("%s: directory loop at sector %d", strings.TrimSuffix(prefix, "/"), dir.LBA)
			}
			return nil
		}
		visited[dir.LBA] = true
		list, err := img.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range list {
			if entries++; entries > maxWalkEntries {
				return fmt.Errorf("more than %d entries", maxWalkEntries)
			}
			p := prefix + e.Name
			if err := fn(p, e, list); err != nil {
				return err
			}
			if e.IsDir {
				if err := walk(e, p+"/", depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(dir, "", 0); err != nil {
		return err
	}
	return loop
}

// Lookup resolves a "/"-separated, case-insensitive path from the root.
func (img *Image) Lookup(path string) (Entry, error) {
	cur := img.root
	path = strings.Trim(path, "/")
	if path == "" {
		return cur, nil
	}

	for _, part := range strings.Split(path, "/") {
		entries, err := img.ReadDir(cur)
		if err != nil {
			return Entry{}, err
		}
		found := false
		for _, e := range entries {
			if strings.EqualFold(e.Name, part) {
				cur, found = e, true
				break
			}
		}
		if !found {
			return Entry{}, fmt.Errorf("%s: not found", path)
		}
	}
	return cur, nil
}

// OpenFile returns a reader over a file entry's content.
func (img *Image) OpenFile(e Entry) (io.Reader, error) {
	if e.IsDir {
		return nil, fmt.Errorf("%s: is a directory", e.Name)
	}
	return io.NewSectionReader(img.r, int64(e.LBA)*sectorSize, int64(e.Size)), nil
}

// Extent returns where a file's content lies in the image: its byte offset
// and size. A file is one contiguous extent (OpenFile reads the same).
func (img *Image) Extent(e Entry) (offset, size int64, err error) {
	if e.IsDir {
		return 0, 0, fmt.Errorf("%s: is a directory", e.Name)
	}
	return int64(e.LBA) * sectorSize, int64(e.Size), nil
}

// dirFlag is the File Flags bit marking a directory record (ECMA-119 §9.1.6).
const dirFlag = 0x02

// assocFlag marks an associated file, e.g. a Macintosh resource fork on a
// hybrid disc, which shares its name with the file it belongs to. ReadDir
// skips these records: the PC view of the disc has no such files.
const assocFlag = 0x04

// parseDirRecord parses one Directory Record (ECMA-119 §9.1).
func parseDirRecord(b []byte) (Entry, error) {
	if len(b) < 34 {
		return Entry{}, fmt.Errorf("directory record too short (%d bytes)", len(b))
	}

	idLen := int(b[32])
	if 33+idLen > len(b) {
		return Entry{}, fmt.Errorf("directory record identifier overruns its record")
	}

	lba := binary.LittleEndian.Uint32(b[2:6])
	size := binary.LittleEndian.Uint32(b[10:14])
	flags := b[25]
	id := string(b[33 : 33+idLen])

	isDir := flags&dirFlag != 0
	return Entry{
		Name:     fileName(id, isDir),
		IsDir:    isDir,
		LBA:      lba,
		Size:     size,
		Modified: parseRecordingTime(b[18:25]),
	}, nil
}

// validName reports whether a file or directory name can be one path
// component: not empty, ".", or "..", with no "/", "\" or control
// character. ECMA-119's d-characters never are; a crafted image's
// identifier could otherwise climb out of an extraction's destination.
func validName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// fileName is the name an identifier gives its file (spec §5.7): a file
// identifier is always "name.ext;version" (ECMA-119 §7.5.1), so a file
// without an extension is recorded as "NAME.;1". A directory identifier
// has neither part.
func fileName(id string, isDir bool) string {
	if isDir {
		return id
	}
	if i := strings.LastIndexByte(id, ';'); i != -1 {
		id = id[:i]
	}
	return strings.TrimSuffix(id, ".")
}

// parseRecordingTime parses a Directory Record's 7-byte recording
// date/time field (ECMA-119 §9.1.5): years since 1900, month, day, hour,
// minute, second, then a GMT offset in signed 15-minute intervals. Returns
// the zero time.Time if the field is unset or not a valid date - parsed
// leniently, same as the rest of this package.
func parseRecordingTime(b []byte) time.Time {
	if len(b) < 7 || (b[0] == 0 && b[1] == 0 && b[2] == 0) {
		return time.Time{}
	}

	year := 1900 + int(b[0])
	month := time.Month(b[1])
	day, hour, min, sec := int(b[2]), int(b[3]), int(b[4]), int(b[5])
	offset := int(int8(b[6])) * 15 * 60
	loc := time.FixedZone("", offset)

	t := time.Date(year, month, day, hour, min, sec, 0, loc)
	if t.Month() != month || t.Day() != day {
		return time.Time{} // out-of-range fields normalized away: not a real date
	}
	return t.UTC()
}
