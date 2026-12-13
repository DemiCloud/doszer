package trace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/libretro"
)

// Headless plays a Cork archive with the tracer on, with no window, for
// frames frames (60 a second), and returns the trace and the core's log.
func Headless(archive, systemDir string, frames int) (trace []byte, coreLog string, err error) {
	core, sdlLibs, err := builtin.Extract()
	if err != nil {
		return nil, "", err
	}
	tmp, err := os.MkdirTemp("", "doszer-trace-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmp)
	name := strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
	content := filepath.Join(tmp, name+".dosz")
	if err := Instrument(archive, content, Seconds); err != nil {
		return nil, "", err
	}
	saves := filepath.Join(tmp, "saves")
	if err := os.Mkdir(saves, 0o755); err != nil {
		return nil, "", err
	}
	os.Setenv("SDL_VIDEODRIVER", "dummy")
	os.Setenv("SDL_AUDIODRIVER", "dummy")
	var log strings.Builder
	closed := false
	err = libretro.Run(libretro.Config{Core: core, SDL: sdlLibs, Content: content, SystemDir: systemDir,
		SaveDir: saves, Title: "trace", Frames: frames, Closed: &closed,
		OnLog:   func(line string) { fmt.Fprintln(&log, line) },
		Options: map[string]string{"dosbox_pure_menu_time": "0", "dosbox_pure_bootos_ramdisk": "diff"}})
	coreLog = log.String()
	if err != nil {
		return nil, coreLog, err
	}
	trace, err = Read(saves, name)
	return trace, coreLog, err
}
