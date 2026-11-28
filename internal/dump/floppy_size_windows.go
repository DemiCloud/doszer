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

var setErrorMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetErrorMode")

// quietDrive stops Windows asking to insert a disk while an empty or
// unreadable drive is read (SEM_FAILCRITICALERRORS): the read fails
// instead, with an error doszer reports. It returns the undo.
func quietDrive() func() {
	old, _, _ := setErrorMode.Call(0x0001)
	return func() { setErrorMode.Call(old) }
}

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
