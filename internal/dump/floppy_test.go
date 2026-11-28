package dump

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// flakyDisk is a disk whose sectors in bad never read, and whose sectors
// in flaky fail their first read.
type flakyDisk struct {
	data  []byte
	bad   map[int64]bool
	flaky map[int64]int
}

func (d *flakyDisk) ReadAt(p []byte, off int64) (int, error) {
	for s := off / sectorSize; s < (off+int64(len(p))+sectorSize-1)/sectorSize; s++ {
		if d.bad[s] {
			return 0, errors.New("CRC error")
		}
		if d.flaky[s] > 0 {
			d.flaky[s]--
			return 0, errors.New("sector not found")
		}
	}
	return copy(p, d.data[off:]), nil
}

func TestReadDisk(t *testing.T) {
	data := make([]byte, 720*1024)
	for i := range data {
		data[i] = byte(i/sectorSize + 1)
	}
	for _, c := range []struct {
		name    string
		bad     []int64
		flaky   map[int64]int
		wantBad []int64
	}{
		{"clean", nil, nil, nil},
		{"flaky sectors read on retry", nil, map[int64]int{5: 1, 20: floppyRetries - 1}, nil},
		{"bad sectors zeroed", []int64{0, 19, 1439}, map[int64]int{3: floppyRetries}, []int64{0, 3, 19, 1439}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := &flakyDisk{data: data, bad: map[int64]bool{}, flaky: map[int64]int{}}
			for _, s := range c.bad {
				d.bad[s] = true
			}
			for s, n := range c.flaky {
				d.flaky[s] = n
			}
			var out bytes.Buffer
			bad, err := readDisk(d, int64(len(data)), &out)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(bad, c.wantBad) {
				t.Errorf("bad = %v, want %v", bad, c.wantBad)
			}
			want := bytes.Clone(data)
			for _, s := range c.wantBad {
				clear(want[s*sectorSize : (s+1)*sectorSize])
			}
			if !bytes.Equal(out.Bytes(), want) {
				t.Error("image differs from the disk")
			}
		})
	}
}

func TestFloppy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a drive letter is needed on Windows")
	}
	src := filepath.Join(t.TempDir(), "fd0")
	disk := bytes.Repeat([]byte{0xF6}, 1440*1024) // no FAT
	if err := os.WriteFile(src, disk, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, want := range []string{"disk1.img", "disk2.img"} {
		res, err := Floppy(src, dir)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(res.Image) != want || res.Size != int64(len(disk)) || len(res.Bad) != 0 {
			t.Errorf("got %s, %d bytes, bad %v", res.Image, res.Size, res.Bad)
		}
		sum := sha1.Sum(disk)
		if res.SHA1 != hex.EncodeToString(sum[:]) {
			t.Errorf("SHA-1 %s", res.SHA1)
		}
		if len(res.Warnings) != 1 {
			t.Errorf("warnings %q, want the missing FAT", res.Warnings)
		}
	}
	if _, err := Floppy("fd0", dir); err == nil {
		t.Error("a relative device was accepted")
	}
}
