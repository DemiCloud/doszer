package dump

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/DemiCloud/doszer/internal/fat"
)

// FloppyResult is what a floppy dump produced.
type FloppyResult struct {
	Image string  // the image written, disk<N>.img in the directory
	Size  int64   // its size, the disk's
	SHA1  string  // its SHA-1, hex
	Bad   []int64 // sectors that couldn't be read, left as zeros
	// Warnings are why DOSBox Pure may not take the image as it is: a size
	// it doesn't mount as a floppy, or no FAT file system (a copy
	// protected or non-DOS disk).
	Warnings []string
}

// sectorSize is a PC floppy's sector size.
const sectorSize = 512

// floppyRetries is how often an unreadable sector is read again before
// it's left as zeros.
const floppyRetries = 5

// FloppyDevice is the device a floppy drive is read through: on Windows
// a drive letter's volume (A: as \\.\A:), elsewhere the path as given
// (/dev/fd0, a USB drive's /dev/sdX).
func FloppyDevice(drive string) (string, error) {
	if runtime.GOOS == "windows" {
		d := strings.TrimSuffix(strings.TrimSuffix(drive, `\`), ":")
		if len(d) != 1 || !('a' <= d[0]|0x20 && d[0]|0x20 <= 'z') {
			return "", fmt.Errorf("%s: name a floppy drive by its letter, e.g. A:", drive)
		}
		return `\\.\` + strings.ToUpper(d) + ":", nil
	}
	if letter := strings.TrimSuffix(drive, `\`); len(letter) == 2 && letter[1] == ':' && isWSL() {
		return "", fmt.Errorf("can't read drive %s under WSL: run doszer.exe, or attach the drive to WSL (usbipd) and name its /dev/sdX", letter)
	}
	if !strings.HasPrefix(drive, "/") {
		return "", fmt.Errorf("%s: name a floppy drive by its device, e.g. /dev/fd0 or /dev/sdb", drive)
	}
	return drive, nil
}

// Floppy reads the disk in a floppy drive to disk<N>.img in dir, N one
// past the disks already there, track by track; a track that fails is
// read again sector by sector, floppyRetries times each, and a sector
// still unreadable is left as zeros and reported.
func Floppy(drive, dir string) (*FloppyResult, error) {
	dev, err := FloppyDevice(drive)
	if err != nil {
		return nil, err
	}
	defer quietDrive()()
	f, err := os.Open(dev)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			if runtime.GOOS == "windows" {
				return nil, fmt.Errorf("%s: %w (run doszer as administrator)", drive, err)
			}
			return nil, fmt.Errorf("%s: %w (add yourself to the disk group, or run as root)", drive, err)
		}
		return nil, fmt.Errorf("%s: %w (is there a disk in the drive?)", drive, err)
	}
	defer f.Close()
	size, err := deviceSize(f)
	if err != nil {
		return nil, fmt.Errorf("%s: disk size: %w (is there a disk in the drive?)", drive, err)
	}
	if size <= 0 || size%sectorSize != 0 || size > 4<<20 {
		return nil, fmt.Errorf("%s: %d bytes is no floppy disk", drive, size)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	res := &FloppyResult{Image: filepath.Join(dir, nextDisk(dir)), Size: size}
	h := sha1.New()
	err = writeNew(res.Image, func(w io.Writer) error {
		bad, err := readDisk(f, size, io.MultiWriter(w, h))
		res.Bad = bad
		return err
	})
	if err != nil {
		return res, fmt.Errorf("%s: %w", drive, err)
	}
	res.SHA1 = hex.EncodeToString(h.Sum(nil))
	if !floppySize(size) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%d bytes is no floppy size DOSBox Pure mounts", size))
	}
	if img, err := os.Open(res.Image); err == nil {
		if _, err := fat.Open(img); err != nil {
			res.Warnings = append(res.Warnings, "no FAT file system: a copy protected or non-DOS disk")
		}
		img.Close()
	}
	return res, nil
}

// nextDisk is the next free disk<N>.img name in dir.
func nextDisk(dir string) string {
	for n := 1; ; n++ {
		name := fmt.Sprintf("disk%d.img", n)
		if _, err := os.Stat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
	}
}

// trackSize is how much readDisk asks for at once: a 1.44 MB disk's
// track (18 sectors), so a bad sector costs one track's re-reads.
const trackSize = 18 * sectorSize

// readDisk copies size bytes of r to w, a track at a time, re-reading a
// failed track sector by sector; the sectors that never read are written
// as zeros and returned.
func readDisk(r io.ReaderAt, size int64, w io.Writer) ([]int64, error) {
	var bad []int64
	buf := make([]byte, trackSize)
	for off := int64(0); off < size; off += trackSize {
		n := int(min(trackSize, size-off))
		b := buf[:n]
		if _, err := r.ReadAt(b, off); err != nil {
			for s := 0; s < n; s += sectorSize {
				sec := b[s : s+sectorSize]
				ok := false
				for try := 0; try < floppyRetries && !ok; try++ {
					_, err := r.ReadAt(sec, off+int64(s))
					ok = err == nil
				}
				if !ok {
					clear(sec)
					bad = append(bad, (off+int64(s))/sectorSize)
				}
			}
		}
		if _, err := w.Write(b); err != nil {
			return bad, err
		}
	}
	return bad, nil
}
