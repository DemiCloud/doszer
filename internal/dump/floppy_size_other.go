//go:build !windows

package dump

import (
	"io"
	"os"
)

// deviceSize is a block device's (or file's) size.
func deviceSize(f *os.File) (int64, error) {
	return f.Seek(0, io.SeekEnd)
}
