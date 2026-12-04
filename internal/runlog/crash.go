package runlog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
)

// Files a crash leaves in a run's folder.
const (
	// CrashFile is the Go runtime's report of a fatal error - a native
	// crash in the core (SIGSEGV, an access violation), a panic in a
	// goroutine - written by the runtime itself as the process dies,
	// when nothing else can run.
	CrashFile = "crash.log"
	// CoreLogFile is the core's own log, every level, kept as the run
	// goes (the last of it; CoreLogFile+".1" the part before).
	CoreLogFile = "core.log"
)

// coreLogMax is how much of the core's log one file keeps.
const coreLogMax = 1 << 20

var crash struct {
	mu   sync.Mutex
	f    *os.File
	core *os.File
	size int64
	dir  string
}

// armCrash makes the Go runtime write a fatal error's report to
// dir/crash.log, besides stderr (which the window's job reads, and a
// run started by a shortcut doesn't have at all).
func armCrash(dir string) {
	f, err := os.Create(filepath.Join(dir, CrashFile))
	if err != nil {
		return
	}
	debug.SetTraceback("all") // every goroutine, not only the one that died
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		f.Close()
		os.Remove(f.Name())
		return
	}
	crash.mu.Lock()
	crash.f, crash.dir = f, dir
	crash.mu.Unlock()
}

// disarmCrash ends armCrash on a clean end: the file is removed, as
// nothing was written to it.
func disarmCrash() {
	crash.mu.Lock()
	defer crash.mu.Unlock()
	if crash.f == nil {
		return
	}
	debug.SetCrashOutput(nil, debug.CrashOptions{})
	name := crash.f.Name()
	crash.f.Close()
	if fi, err := os.Stat(name); err == nil && fi.Size() == 0 {
		os.Remove(name)
	}
	if crash.core != nil {
		crash.core.Close()
	}
	crash.f, crash.core, crash.size = nil, nil, 0
}

// CoreLog appends a line of the core's log to the run's core.log, as
// it comes: if the core takes the process down, what it said last is
// still there. Without a run being recorded it does nothing.
func CoreLog(line string) {
	crash.mu.Lock()
	defer crash.mu.Unlock()
	if crash.f == nil {
		return
	}
	if crash.core == nil {
		f, err := os.Create(filepath.Join(crash.dir, CoreLogFile))
		if err != nil {
			return
		}
		crash.core = f
	}
	if crash.size >= coreLogMax {
		name := crash.core.Name()
		crash.core.Close()
		os.Rename(name, name+".1")
		f, err := os.Create(name)
		if err != nil {
			crash.core, crash.size = nil, 0
			return
		}
		crash.core, crash.size = f, 0
	}
	n, _ := fmt.Fprintf(crash.core, "%s\n", strings.TrimRight(line, "\r\n"))
	crash.size += int64(n)
}

// crashed reports whether the run in dir died of a fatal error, and
// its first line.
func crashed(dir string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(dir, CrashFile))
	if err != nil || len(data) == 0 {
		return "", false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	return strings.TrimSpace(line), true
}

// Recover is deferred by main: a panic on the main goroutine is saved
// with its stack as the run's crash.log and the run finished as failed,
// then the panic is reported on stderr and the process exits 2, as an
// unrecovered panic does.
func Recover() {
	v := recover()
	if v == nil {
		return
	}
	msg := fmt.Sprintf("panic: %v", v)
	stack := debug.Stack()
	Attach(CrashFile, []byte(msg+"\n\n"+string(stack)))
	Finish(errors.New(msg))
	fmt.Fprintf(os.Stderr, "%s\n\n%s", msg, stack)
	os.Exit(2)
}
