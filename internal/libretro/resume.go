package libretro

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"unsafe"
)

// resume loads the save state in path (gzip or plain) into the core.
// A state is as large as the core's own, so a file that isn't is
// refused before the core sees it.
func resume(path string) error {
	if core.serializeSize == nil || core.unserialize == nil {
		return errors.New("--state: the core can't load save states")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("--state: %w", err)
	}
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		z, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("--state %s: %w", path, err)
		}
		if data, err = io.ReadAll(io.LimitReader(z, stateMax+1)); err != nil {
			return fmt.Errorf("--state %s: %w", path, err)
		}
	}
	if n := core.serializeSize(); n == 0 || uintptr(len(data)) != n {
		return fmt.Errorf("--state %s: %d bytes, the core's state is %d (another archive, core version or options?)", path, len(data), n)
	}
	if !core.unserialize(unsafe.Pointer(&data[0]), uintptr(len(data))) {
		return fmt.Errorf("--state %s: the core refused it", path)
	}
	return nil
}
