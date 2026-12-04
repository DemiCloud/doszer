package libretro

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// coreInfo describes what a crash report needs to place an address in
// the core: its file and size, where it was loaded (the handle is the
// base address on Windows; elsewhere, its lines of /proc/self/maps),
// and what it was asked to run.
func coreInfo(cfg Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "core: %s\n", cfg.Core)
	if fi, err := os.Stat(cfg.Core); err == nil {
		fmt.Fprintf(&b, "size: %d\n", fi.Size())
	}
	fmt.Fprintf(&b, "os: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "content: %s\n", cfg.Content)
	fmt.Fprintf(&b, "system: %s\nsaves: %s\n", cfg.SystemDir, cfg.SaveDir)
	if runtime.GOOS == "windows" {
		fmt.Fprintf(&b, "base: %#x\n", coreHandle)
	}
	if data, err := os.ReadFile("/proc/self/maps"); err == nil {
		base := filepath.Base(cfg.Core)
		for _, l := range strings.Split(string(data), "\n") {
			if strings.HasSuffix(l, base) {
				fmt.Fprintf(&b, "map: %s\n", l)
			}
		}
	}
	keys := make([]string, 0, len(cfg.Options))
	for k := range cfg.Options {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "option: %s = %s\n", k, cfg.Options[k])
	}
	return b.String()
}
