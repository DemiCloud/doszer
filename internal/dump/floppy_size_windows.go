//go:build windows

package dump

import (
	"encoding/binary"
	"os"
	"syscall"
)

// ioctlDiskGetLengthInfo is IOCTL_DISK_GET_LENGTH_INFO (winioctl.h): a
// volume's size, which a volume handle's file size doesn't give.
const ioctlDiskGetLengthInfo = 0x7405C

// deviceSize is a volume's size (a drive letter's \\.\A:), or a file's.
func deviceSize(f *os.File) (int64, error) {
	var out [8]byte
	var n uint32
	err := syscall.DeviceIoControl(syscall.Handle(f.Fd()), ioctlDiskGetLengthInfo, nil, 0, &out[0], uint32(len(out)), &n, nil)
	if err != nil {
		fi, serr := f.Stat()
		if serr != nil || !fi.Mode().IsRegular() {
			return 0, err
		}
		return fi.Size(), nil
	}
	return int64(binary.LittleEndian.Uint64(out[:])), nil
}
