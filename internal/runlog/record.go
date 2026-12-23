package runlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/DemiCloud/DemiBase"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/status"
)

// Stdout and Stderr are what doszer prints through: the process's own
// standard output and error, and, while a run is recorded, its
// transcript, a timestamped line each. Writing is synchronous, so the
// terminal sees output exactly as it would without a recorder.
var (
	Stdout io.Writer = &stream{tag: "out", file: func() *os.File { return os.Stdout }}
	Stderr io.Writer = &stream{tag: "err", file: func() *os.File { return os.Stderr }}
)

type stream struct {
	tag     string
	file    func() *os.File
	partial []byte // an unfinished line, under rec.mu
}

func (s *stream) Write(p []byte) (int, error) {
	q := Escape(p)
	n, err := s.file().Write(q)
	mu.Lock()
	if rec != nil && !rec.done {
		rec.lines(s, q[:n])
	}
	mu.Unlock()
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Escape writes control characters in p visibly (\x1b, \u009b), so text
// from an archive - a ZIP comment, a file or parent name, a CUE sheet's
// FILE - can't drive the terminal (set its title, clear the screen): C0
// but tab, line feed and carriage return, DEL, and C1. p is returned as
// it is when it has none.
func Escape(p []byte) []byte {
	if !bytes.ContainsFunc(p, isControl) {
		return p
	}
	var b bytes.Buffer
	for len(p) > 0 {
		r, size := utf8.DecodeRune(p)
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte(p[0]) // not UTF-8: as it is
		case isControl(r) && r < 0x80:
			fmt.Fprintf(&b, "\\x%02x", r)
		case isControl(r):
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			b.Write(p[:size])
		}
		p = p[size:]
	}
	return b.Bytes()
}

func isControl(r rune) bool {
	return r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0x7f || r >= 0x80 && r < 0xa0
}

var (
	mu  sync.Mutex
	rec *recorder // the run being recorded, or nil
)

type recorder struct {
	r          *Report
	transcript *os.File
	done       bool
}

// Start records the run of command with args into a new folder under
// logsDir, until Finish. versions are the programs' versions to record
// (doszer's, the embedded DOSBox Pure's, ...).
func Start(logsDir, command string, args []string, versions map[string]string) error {
	mu.Lock()
	defer mu.Unlock()
	if rec != nil {
		return errors.New("runlog: already recording")
	}
	now := time.Now()
	session, err := sessionFolder(logsDir, now)
	if err != nil {
		return err
	}
	reapDead(logsDir)
	id, dir, err := runFolder(filepath.Join(logsDir, session), command)
	if err != nil {
		return err
	}
	id = session + "/" + id
	cwd, _ := os.Getwd()
	r := &Report{
		ID: id, Session: session, Command: command, Args: args, Dir: cwd,
		Started: now, Result: ResultRunning, PID: os.Getpid(), Versions: versions,
		OS: runtime.GOOS + "/" + runtime.GOARCH, dir: dir,
	}
	t, err := os.Create(filepath.Join(dir, TranscriptFile))
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	fmt.Fprintf(t, "# %s\n# started %s in %s\n", r.CommandLine(), now.Format(time.RFC3339), cwd)
	rec = &recorder{r: r, transcript: t}
	if err := rec.save(); err != nil {
		t.Close()
		os.RemoveAll(dir)
		rec = nil
		return err
	}
	armCrash(dir)
	status.SetHook(stepDone)
	interrupt.OnExit(func() { Finish(errInterrupted) })
	return nil
}

var errInterrupted = errors.New("interrupted")

// errFatal is a native fault: the run ends "crashed".
var errFatal = errors.New("fatal")

// Ended records how a session is ending ("the window was closed"): a
// "# ended:" line in the transcript and the report's Ended, saved at
// once, so a process that dies before Finish still says what it was
// doing. The first cause stays.
func Ended(cause string) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done || rec.r.Ended != "" {
		return
	}
	rec.r.Ended = cause
	fmt.Fprintf(rec.transcript, "# ended: %s\n", cause)
	rec.save()
}

// Note adds a "# text" line to the transcript: something the run
// observed, not a step or output. It is not an end (Ended).
func Note(text string) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	fmt.Fprintf(rec.transcript, "# %s\n", strings.ReplaceAll(text, "\n", " "))
}

// Fatal ends the run as crashed, for a fault the process is dying of:
// the report (a file's text, attached as name) is written first, then
// the run finished, as quickly as it can, with no wait for a lock a
// dying thread may hold.
func Fatal(name, cause, report string) {
	if !mu.TryLock() {
		return
	}
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	os.WriteFile(filepath.Join(rec.r.dir, filepath.Base(name)), []byte(report), 0o644)
	rec.r.Files = append(rec.r.Files, filepath.Base(name))
	rec.r.Ended = cause
	fmt.Fprintf(rec.transcript, "# ended: %s\n", cause)
	finishLocked(fmt.Errorf("%w: %s", errFatal, cause))
}

// NewSession names a new session: when it started, to the
// millisecond, so session folders sort by date.
func NewSession(t time.Time) string { return t.Format("20060102-150405.000") }

// sessionFolder returns the session the run belongs to: SessionEnv's
// (the window's flow, its folder made by its first run), else a new one
// of its own, made unique if another started at the same moment.
func sessionFolder(logsDir string, t time.Time) (string, error) {
	if s := os.Getenv(SessionEnv); s != "" {
		if s != filepath.Base(s) || s == "." || s == ".." {
			return "", fmt.Errorf("%s=%q: not a session name", SessionEnv, s)
		}
		return s, os.MkdirAll(filepath.Join(logsDir, s), 0o755)
	}
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		return "", err
	}
	base := NewSession(t)
	for i := 0; ; i++ {
		s := base
		if i > 0 {
			s = fmt.Sprintf("%s-%d", base, i+1)
		}
		err := os.Mkdir(filepath.Join(logsDir, s), 0o755)
		if err == nil {
			return s, nil
		}
		if !errors.Is(err, os.ErrExist) || i > 100 {
			return "", err
		}
	}
}

// runFolder makes the run's folder in its session's: its place in the
// session and its command (01-dump, 02-init...), numbered because a
// session can run a command twice (two discs, an install again).
func runFolder(sessionDir, command string) (id, dir string, err error) {
	ents, err := os.ReadDir(sessionDir)
	if err != nil {
		return "", "", err
	}
	n := 0
	for _, e := range ents {
		if e.IsDir() {
			n++
		}
	}
	for i := n + 1; i < n+100; i++ {
		id = fmt.Sprintf("%02d-%s", i, command)
		dir = filepath.Join(sessionDir, id)
		if err = os.Mkdir(dir, 0o755); err == nil {
			return id, dir, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
	}
	return "", "", err
}

// Active reports whether a run is being recorded.
func Active() bool {
	mu.Lock()
	defer mu.Unlock()
	return rec != nil && !rec.done
}

// Dir is the folder of the run being recorded; empty when none is.
func Dir() string {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return ""
	}
	return rec.r.dir
}

// Update changes the report being recorded, if any, and saves it.
func Update(f func(r *Report)) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	f(rec.r)
	rec.save()
}

// Decide records a choice doszer made itself, in the report and the
// transcript.
func Decide(what, choice, why string) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	rec.r.Decisions = append(rec.r.Decisions, Decision{What: what, Choice: choice, Why: why})
	line := what + ": " + choice
	if why != "" {
		line += " (" + why + ")"
	}
	rec.write("why", line)
	rec.save()
}

// Logf adds a line to the transcript only: detail a terminal doesn't
// show.
func Logf(format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	for _, l := range strings.Split(strings.TrimRight(fmt.Sprintf(format, args...), "\n"), "\n") {
		rec.write("log", l)
	}
}

// Attach saves data as name in the run's folder, listed in the report.
func Attach(name string, data []byte) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	name = filepath.Base(name)
	if err := os.WriteFile(filepath.Join(rec.r.dir, name), data, 0o644); err != nil {
		rec.write("log", "attach "+name+": "+err.Error())
		return
	}
	for _, f := range rec.r.Files {
		if f == name {
			return
		}
	}
	rec.r.Files = append(rec.r.Files, name)
	rec.save()
}

// AttachAt is Attach for a file in a folder below the run's: rel is
// slash-separated and already safe (no "..", no empty part), as a name
// from outside must be made first.
func AttachAt(rel string, data []byte) {
	mu.Lock()
	defer mu.Unlock()
	if rel == "" || rel != path.Clean(rel) || path.IsAbs(rel) || strings.HasPrefix(rel, "../") || strings.Contains(rel, "\\") {
		return
	}
	if rec == nil || rec.done {
		return
	}
	dst := filepath.Join(rec.r.dir, filepath.FromSlash(rel))
	err := os.MkdirAll(filepath.Dir(dst), 0o755)
	if err == nil {
		err = os.WriteFile(dst, data, 0o644)
	}
	if err != nil {
		rec.write("log", "attach "+rel+": "+err.Error())
		return
	}
	for _, f := range rec.r.Files {
		if f == rel {
			return
		}
	}
	rec.r.Files = append(rec.r.Files, rel)
	rec.save()
}

// AttachFile attaches the file at path as name; a file that can't be
// read is noted in the transcript.
func AttachFile(name, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		Logf("attach %s: %v", name, err)
		return
	}
	Attach(name, data)
}

// Finish ends the run: its result from err, its duration, and the
// report saved for the last time. Output after it is no longer
// recorded.
func Finish(err error) {
	mu.Lock()
	defer mu.Unlock()
	finishLocked(err)
}

func finishLocked(err error) {
	if rec == nil || rec.done {
		return
	}
	for _, s := range []*stream{Stdout.(*stream), Stderr.(*stream)} {
		if len(s.partial) > 0 {
			rec.lines(s, []byte("\n"))
		}
	}
	r := rec.r
	r.Seconds = time.Since(r.Started).Seconds()
	switch {
	case errors.Is(err, errInterrupted):
		r.Result = ResultInterrupted
	case errors.Is(err, errFatal):
		r.Result, r.Error = ResultCrashed, strings.TrimPrefix(err.Error(), errFatal.Error()+": ")
	case err != nil:
		r.Result, r.Error = ResultFailed, err.Error()
	default:
		r.Result = ResultOK
	}
	end := "# " + r.Result
	if r.Error != "" {
		end += ": " + strings.ReplaceAll(r.Error, "\n", "; ")
	}
	fmt.Fprintf(rec.transcript, "%s after %s\n", end, r.Duration().Round(time.Millisecond))
	rec.transcript.Close()
	rec.save()
	rec.done = true
	disarmCrash()
}

// stepDone is status's hook: a step's timing, in the report and the
// transcript. status holds its own lock while calling it.
func stepDone(step string, started time.Time, d time.Duration, ok bool) {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	rec.r.Steps = append(rec.r.Steps, Step{Name: step, Started: started, Seconds: d.Seconds(), OK: ok})
	mark := "done"
	if !ok {
		mark = "failed"
	}
	rec.write("step", fmt.Sprintf("%s: %s (%s)", step, mark, d.Round(time.Millisecond)))
}

// lines adds p's complete lines to the transcript, keeping a partial
// line for the next write; of a line rewritten with \r (progress), only
// its last state. A "[WARN] " line is also a warning in the report.
func (rc *recorder) lines(s *stream, p []byte) {
	s.partial = append(s.partial, p...)
	for {
		i := bytes.IndexByte(s.partial, '\n')
		if i < 0 {
			break
		}
		l := strings.TrimSuffix(string(s.partial[:i]), "\r")
		s.partial = s.partial[i+1:]
		if j := strings.LastIndexByte(l, '\r'); j >= 0 {
			l = l[j+1:]
		}
		rc.write(s.tag, l)
		if w, ok := strings.CutPrefix(l, "[WARN] "); ok {
			rc.r.Warnings = append(rc.r.Warnings, w)
		}
	}
}

// write adds one line to the transcript: time, tag, text.
func (rc *recorder) write(tag, line string) {
	fmt.Fprintf(rc.transcript, "%s %-4s %s\n", time.Now().Format("15:04:05.000"), tag, line)
}

// save writes the report, through a temporary file so a reader never
// sees half of it.
func (rc *recorder) save() error {
	data, err := json.MarshalIndent(rc.r, "", "  ")
	if err != nil {
		return err
	}
	if err := demibase.WriteFile(filepath.Join(rc.r.dir, ReportFile), append(data, '\n'), 0o644); err != nil {
		return err
	}
	return writeSession(filepath.Dir(rc.r.dir))
}

// SettingsFor records the settings in effect for sourceDir ("" for
// none), with where each came from.
func SettingsFor(sourceDir string) {
	if !Active() {
		return
	}
	s, err := config.Settings(sourceDir)
	if err != nil {
		Logf("settings: %v", err)
		return
	}
	Update(func(r *Report) { r.Settings = s })
}

// reset forgets the recorder, for tests.
func reset() {
	mu.Lock()
	rec = nil
	mu.Unlock()
	status.SetHook(nil)
}

// Discard drops the run being recorded, folder and all: a command that
// turned out to change nothing (set with no change only shows).
func Discard() {
	mu.Lock()
	defer mu.Unlock()
	if rec == nil || rec.done {
		return
	}
	rec.transcript.Close()
	disarmCrash()
	os.RemoveAll(rec.r.dir)
	removeOrIndex(filepath.Dir(rec.r.dir))
	rec.done = true
}
