package dump

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/fat"
)

// IsDiskImage reports whether p names a floppy or hard disk image by its
// extension: .img, .ima or .vfd (a raw FAT disk, partitioned or not), or
// .imd (ImageDisk, converted).
func IsDiskImage(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".img", ".ima", ".vfd", ".imd":
		return true
	}
	return false
}

// DiskResult is what ImportDisk wrote.
type DiskResult struct {
	Image string
	// An ImageDisk image's sectors not imaged (left as zeros), imaged
	// with a data error (kept as read) and with a deleted-data mark.
	Bad, Errors, Deleted []int64
	// Reused is set when dir already held this image under its name.
	Reused bool
}

// ImportDisk copies a FAT disk image (a floppy, or a hard disk) into dir
// as it is, as Import keeps a disc: DOSBox Pure mounts the first floppy
// image in the content as A: (dosbox_pure_libretro.cpp, init_dosbox:
// "Mount the first found cdrom image as well as the first found
// floppy"), so an installer runs from A: as from its disk. A .vfd is
// copied as .img, which DOSBox Pure takes; an ImageDisk .imd, which it
// doesn't (only IMG, IMA, VHD and JRC: DBP_Mount), is converted to .img.
// DOSBox Pure checks a floppy image's size against its geometry list
// (init_dosbox_parse_drives), so one of another size is refused here.
// The same image already in dir under its name is reused (a retried
// import); a different one there is an error.
func ImportDisk(image, dir string) (*DiskResult, error) {
	f, err := os.Open(image)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	res := &DiskResult{}
	var src interface {
		io.ReadSeeker
		io.ReaderAt
	} = f
	size := fi.Size()
	ext := strings.ToLower(filepath.Ext(image))
	if ext == ".imd" {
		disk, err := decodeIMD(f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", image, err)
		}
		res.Bad, res.Errors, res.Deleted = disk.Bad, disk.Errors, disk.Deleted
		src, size = bytes.NewReader(disk.Data), int64(len(disk.Data))
	}
	// The size first: a FAT boot sector is only read once it can be a
	// floppy's.
	if size < 2949120 && !floppySize(size) {
		return nil, fmt.Errorf("%s: %d bytes is no floppy size DOSBox Pure mounts", image, size)
	}
	if _, err := fat.Open(src); err != nil {
		return nil, fmt.Errorf("%s: %w", image, err)
	}
	name := filepath.Base(image)
	if ext == ".vfd" || ext == ".imd" {
		name = strings.TrimSuffix(name, filepath.Ext(name)) + ".img"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	res.Image = filepath.Join(dir, name)
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if same, err := sameContent(res.Image, io.LimitReader(src, size)); err != nil {
		return nil, err
	} else if same {
		res.Reused = true
		return res, nil
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if err := writeNew(res.Image, func(w io.Writer) error { _, err := io.Copy(w, src); return err }); err != nil {
		return nil, err
	}
	os.Chtimes(res.Image, fi.ModTime(), fi.ModTime())
	return res, nil
}

// floppySize reports whether size is a floppy DOSBox Pure mounts: a size
// in its DiskGeometryList (src/ints/bios_disk.cpp), or that plus 1 KB.
func floppySize(size int64) bool {
	for _, kb := range []int64{160, 180, 200, 320, 360, 400, 720, 1200, 1440, 1520, 1680, 1720, 1840, 2880} {
		if size == kb*1024 || size == kb*1024+1024 {
			return true
		}
	}
	return false
}
