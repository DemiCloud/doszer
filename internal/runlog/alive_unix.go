//go:build !windows

package runlog

import (
	"errors"
	"syscall"
)

// processAlive reports whether the process pid still runs.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
