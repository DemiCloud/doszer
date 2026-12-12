package corkinstall

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"sort"
	"time"

	"github.com/DemiCloud/doszer/internal/iso9660"
)

// isoFS shows an ISO 9660 image as an fs.FS. Names match without regard
// to ASCII case, as on the disc's own filesystem; Joliet and Rock Ridge
// are ignored, as in the media identity.
type isoFS struct{ img *iso9660.Image }

var _ fs.ReadDirFS = isoFS{}

func (f isoFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		name = ""
	}
	e, err := f.img.Lookup(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if e.IsDir {
		return &isoDir{fs: f, e: e, name: name}, nil
	}
	r, err := f.img.OpenFile(e)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return &isoFile{Reader: r, e: e}, nil
}

func (f isoFS) ReadDir(name string) ([]fs.DirEntry, error) {
	d, err := f.Open(name)
	if err != nil {
		return nil, err
	}
	dir, ok := d.(*isoDir)
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: errors.New("not a directory")}
	}
	return dir.ReadDir(-1)
}

type isoFile struct {
	io.Reader
	e iso9660.Entry
}

func (f *isoFile) Stat() (fs.FileInfo, error) { return info{f.e}, nil }
func (f *isoFile) Close() error               { return nil }

type isoDir struct {
	fs   isoFS
	e    iso9660.Entry
	name string
	list []fs.DirEntry
	read bool
}

func (d *isoDir) Stat() (fs.FileInfo, error) { return info{d.e}, nil }
func (d *isoDir) Close() error               { return nil }
func (d *isoDir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}

func (d *isoDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.read {
		ents, err := d.fs.img.ReadDir(d.e)
		if err != nil {
			return nil, &fs.PathError{Op: "readdir", Path: d.name, Err: err}
		}
		for _, e := range ents {
			d.list = append(d.list, fs.FileInfoToDirEntry(info{e}))
		}
		sort.Slice(d.list, func(i, j int) bool { return d.list[i].Name() < d.list[j].Name() })
		d.read = true
	}
	if n <= 0 {
		out := d.list
		d.list = nil
		return out, nil
	}
	if len(d.list) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(d.list))
	out := d.list[:n]
	d.list = d.list[n:]
	return out, nil
}

type info struct{ e iso9660.Entry }

func (i info) Name() string { return path.Base(i.e.Name) }
func (i info) Size() int64  { return int64(i.e.Size) }
func (i info) Mode() fs.FileMode {
	if i.e.IsDir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}
func (i info) ModTime() time.Time { return i.e.Modified }
func (i info) IsDir() bool        { return i.e.IsDir }
func (i info) Sys() any           { return nil }
