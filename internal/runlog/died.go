package runlog

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// reapSessions is how many of the newest session folders reapDead looks
// at.
const reapSessions = 8

// reapDead marks the runs of dead processes: a run whose report still
// says "running" but whose process is gone never finished (a native
// crash, a kill, a power cut). Its result becomes "died", saying what
// it was last doing (Ended) and how long it lasted (the transcript's
// last write).
func reapDead(logsDir string) {
	ents, err := os.ReadDir(logsDir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) > reapSessions {
		names = names[len(names)-reapSessions:]
	}
	for _, n := range names {
		for _, r := range sessionRuns(filepath.Join(logsDir, n)) {
			if r.Result != ResultRunning || r.PID == 0 || r.PID == os.Getpid() || processAlive(r.PID) {
				continue
			}
			r.Result, r.Error = ResultDied, "the process ended without finishing the run"
			if r.Ended != "" {
				r.Error += " (" + r.Ended + ")"
			}
			if fi, err := os.Stat(filepath.Join(r.dir, TranscriptFile)); err == nil && fi.ModTime().After(r.Started) {
				r.Seconds = fi.ModTime().Sub(r.Started).Seconds()
			}
			rc := &recorder{r: r}
			if rc.save() == nil {
				if t, err := os.OpenFile(filepath.Join(r.dir, TranscriptFile), os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
					t.WriteString("# died: " + strings.TrimPrefix(r.Error, "the process ended without finishing the run") + "\n")
					t.Close()
				}
			}
		}
	}
}
