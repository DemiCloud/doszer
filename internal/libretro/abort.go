package libretro

import (
	"fmt"
	"strings"
	"sync"
)

// DOSBox Pure reports a fatal emulator error (an E_Exit) through
// DBP_Crash (dosbox_pure_libretro.cpp): it logs "[DOSBOX] Crash: <msg>"
// at RETRO_LOG_WARN, keeps the message, and has the next retro_run call
// DBP_Shutdown, which notifies "DOS crashed: <msg>" at RETRO_LOG_ERROR
// and leaves the core in its shut-down state (its on-screen menu, where
// the user can restart). There is no RETRO_ENVIRONMENT_SHUTDOWN and no
// reset: only the log line and the notification tell.
const (
	crashLogPrefix    = "[DOSBOX] Crash: "
	crashNotifyPrefix = "DOS crashed: "
	logTailMax        = 50 // core log lines kept for an abort's report
)

// Abort is the error of a session the core ended with a fatal emulator
// error, not the guest or the user.
type Abort struct {
	Frame   int      // the frame the host saw it after
	Message string   // DOSBox's own text, e.g. "INT:Inner level:Stack segment not writable"
	Log     []string // the last core log lines, oldest first
}

func (a *Abort) Error() string {
	return fmt.Sprintf("DOSBox aborted at frame %d: %s", a.Frame, a.Message)
}

// Report is the abort as text: the message, the frame, the log's tail.
func (a *Abort) Report() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nframe: %d\n\nlast %d core log lines:\n", a.Message, a.Frame, len(a.Log))
	for _, l := range a.Log {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// coreWatch is what the log callback (called from the core's emulation
// thread) leaves for the main loop.
var coreWatch struct {
	mu    sync.Mutex
	tail  []string
	crash string
	log   func(string)
}

func watchReset(log func(string)) {
	coreWatch.mu.Lock()
	coreWatch.tail, coreWatch.crash, coreWatch.log = nil, "", log
	coreWatch.mu.Unlock()
}

// watchLine records one core log line, and the abort it announces.
func watchLine(line string) {
	coreWatch.mu.Lock()
	defer coreWatch.mu.Unlock()
	line = strings.TrimRight(line, "\r\n")
	coreWatch.tail = append(coreWatch.tail, line)
	if len(coreWatch.tail) > logTailMax {
		coreWatch.tail = coreWatch.tail[len(coreWatch.tail)-logTailMax:]
	}
	if coreWatch.crash == "" {
		if m, ok := strings.CutPrefix(line, crashLogPrefix); ok {
			coreWatch.crash = m
		}
	}
	if coreWatch.log != nil {
		coreWatch.log(line)
	}
}

// watchNotify handles a core message (retro_message_ext): the same abort,
// should the log line have been missed.
func watchNotify(msg string) {
	if m, ok := strings.CutPrefix(msg, crashNotifyPrefix); ok {
		coreWatch.mu.Lock()
		if coreWatch.crash == "" {
			coreWatch.crash = m
		}
		coreWatch.mu.Unlock()
	}
}

// watchAbort is the abort the core announced, nil if none.
func watchAbort(frame int) *Abort {
	coreWatch.mu.Lock()
	defer coreWatch.mu.Unlock()
	if coreWatch.crash == "" {
		return nil
	}
	return &Abort{Frame: frame, Message: coreWatch.crash, Log: append([]string(nil), coreWatch.tail...)}
}

func watchCrashed() bool {
	coreWatch.mu.Lock()
	defer coreWatch.mu.Unlock()
	return coreWatch.crash != ""
}
