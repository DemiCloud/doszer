package libretro

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// curFrame is the host frame the core is running in (the core logs from
// its own thread), so its log lines can say when they came.
var curFrame atomic.Int64

// progress follows the programs the core says it runs. DOSBox Pure logs
// "[DOSBOX STATUS] Program: NAME - Cycles: ..." as each starts
// (dosbox_pure_libretro.cpp); PUREMENU runs at the start of every boot,
// so a second one is the core booting again: its DOS ended (a guest
// reboot, a program that returned to the menu, ...) and the content
// started over.
var progress struct {
	mu    sync.Mutex
	begun time.Time
	last  string
	boots int
}

func progressReset() {
	progress.mu.Lock()
	progress.begun, progress.last, progress.boots = time.Now(), "", 0
	progress.mu.Unlock()
	curFrame.Store(0)
}

// coreStamp is the prefix of a core.log line: seconds since the session
// began, and the host frame.
func coreStamp() string {
	progress.mu.Lock()
	begun := progress.begun
	progress.mu.Unlock()
	return fmt.Sprintf("+%.3fs f%d ", time.Since(begun).Seconds(), curFrame.Load())
}

const statusPrefix = "[DOSBOX STATUS] Program: "

// coreProgress is the transcript note for a core log message that says
// a program started or the core booted again; "" for any other.
func coreProgress(msg string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(msg), statusPrefix)
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, " - ")
	progress.mu.Lock()
	defer progress.mu.Unlock()
	if name == progress.last || name == "" {
		return ""
	}
	progress.last = name
	at := fmt.Sprintf("at frame %d (%.1fs)", curFrame.Load(), time.Since(progress.begun).Seconds())
	if name == "PUREMENU" {
		progress.boots++
		if progress.boots > 1 {
			return fmt.Sprintf("core booted again %s", at)
		}
	}
	return fmt.Sprintf("program %s %s", name, at)
}
