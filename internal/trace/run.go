package trace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/libretro"
)

// Headless plays an archive with tracing on (the core's DOS trace, and
// Cork's for a Cork game), with no window, for frames frames (60 a
// second), and returns Cork's trace (nil if not a Cork game) and the core's log.
func Headless(archive, systemDir string, frames, seconds int) (trace []byte, coreLog string, err error) {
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
	cork, err := Instrument(archive, content, seconds)
	if err != nil {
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
		Options: map[string]string{"dosbox_pure_menu_time": "0", "dosbox_pure_bootos_ramdisk": "diff", "dosbox_pure_trace": "true"}})
	coreLog = log.String()
	if err != nil {
		return nil, coreLog, err
	}
	if !cork {
		return nil, coreLog, nil
	}
	trace, err = Read(saves, name)
	return trace, coreLog, err
}
