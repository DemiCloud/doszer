package gui

import (
	"errors"
	"github.com/DemiCloud/DemiGlass/ui"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/DemiCloud/doszer/internal/runlog"
)

// dialog is a modal message, question, or a doszer command's live
// output. Every action the window takes on archives is a doszer command,
// run as a process of its own and shown with its command line, so the
// command line can always do what the window does - but deleting files
// (libraryactions.go), which needs no doszer.
type dialog struct {
	title     string
	lines     []string // the message, or the command line above the output
	buttons   []dialogButton
	job       *job
	scroll    int       // output lines scrolled up from the end
	seen      int       // output lines last drawn: a scrolled-up view holds still as more come
	field     *ui.Field // an input below the lines (a file name), or nil
	rows      []dialogRow
	image     *texture             // shown above the lines, centred (About)
	imageS    int32                // its size, logical pixels
	imageMenu func() []ui.MenuItem // a right click on the image (its menu)

	app    *app       // set while shown
	ud     *ui.Dialog // the ui modal while shown
	shown  bool
	center bool // centre the title and lines
	checks []dialogCheck

	// A background job's: what it works on (one at a time per key), and
	// what to say when it's done. Its dialog shows only if it fails.
	background bool
	bgKey      string
	bgDone     string
}

// bgWaiting are background jobs waiting for one on the same key.
type bgItem struct {
	title, key, done string
	args             []string
	after            func(error)
}

// dialogCheck is a checkbox below a dialog's message: an option of the
// action its buttons take (also delete the saves).
type dialogCheck struct {
	label string
	on    *bool
}

// dialogRow is a row of a dialog's table: a name, a value, and a link
// opened with the system's handler when clicked.
type dialogRow struct{ name, value, link string }

type dialogButton struct {
	label string
	style int
	fn    func() // nil: closes the dialog
	keep  bool   // the dialog stays open (Copy, Stop)
}

// job runs steps one after the other: doszer commands, each its own
// process, or pauses for the user (insert the next disc).
type job struct {
	steps   []step
	cur     int // the step running
	cmd     *exec.Cmd
	mu      sync.Mutex
	out     []byte
	done    bool
	waiting bool // at a pause step, for Continue
	err     error
	after   func(err error) // on the window's thread, once done
	notify  chan error
	stopped bool
	session string // runlog.SessionEnv for every step: one flow's runs, listed together
}

// step is a doszer command (args), or, with prompt set, a pause asking
// the user to do something first.
type step struct {
	args   []string
	prompt string
	env    []string                 // KEY=VALUE added to the command's environment
	late   func() ([]string, error) // args, worked out when the step starts: they depend on an earlier step's result
}

func (j *job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.out = append(j.out, p...)
	if len(j.out) > 1<<20 {
		j.out = j.out[len(j.out)-1<<20:]
	}
	return len(p), nil
}

// lines returns the output so far, a line each.
func (j *job) lines() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := strings.ReplaceAll(string(j.out), "\r\n", "\n")
	// A progress line rewritten with \r keeps only its last state.
	var out []string
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if i := strings.LastIndexByte(l, '\r'); i >= 0 {
			l = l[i+1:]
		}
		out = append(out, strings.ReplaceAll(l, "\t", "    "))
	}
	return out
}

// alert opens a dialog with a message and an OK button.
func (a *app) alert(title string, lines ...string) {
	a.openDialog(&dialog{title: title, lines: lines, buttons: []dialogButton{{label: "OK", style: btnAccent}}})
}

// confirm asks before doing fn.
func (a *app) confirm(title, action string, fn func(), lines ...string) {
	a.openDialog(&dialog{title: title, lines: lines, buttons: []dialogButton{
		{label: "Cancel"},
		{label: action, style: btnAccent, fn: fn},
	}})
}

// runDoszer runs `doszer args...` and shows its output; after, if set,
// runs once it ends (rescan, ...).
func (a *app) runDoszer(title string, args []string, after func(err error)) {
	a.runSteps(title, []step{{args: args}}, after)
}

// runBackground runs a doszer command without a dialog - its progress
// in the status bar, done said there - opening its dialog only if it
// fails. Commands with the same key (an archive's path) run one after
// another: two saves to one archive never overlap.
func (a *app) runBackground(title, key, done string, args []string, after func(error)) {
	for _, d := range a.jobs {
		if d.background && d.bgKey == key {
			a.bgWaiting = append(a.bgWaiting, bgItem{title, key, done, args, after})
			return
		}
	}
	j := &job{steps: []step{{args: args}}, after: after, notify: make(chan error, 1), session: newSession()}
	d := &dialog{title: title, job: j, background: true, bgKey: key, bgDone: done}
	a.jobs = append(a.jobs, d)
	a.startStep(d)
}

// saving reports whether a background job on key is running or
// waiting: an editor opened now would read the archive before it.
func (a *app) saving(key string) bool {
	for _, d := range a.jobs {
		if d.background && d.bgKey == key && !d.job.done {
			return true
		}
	}
	for _, w := range a.bgWaiting {
		if w.key == key {
			return true
		}
	}
	return false
}

// backgroundStatus is what the status bar says of background jobs, or
// "".
func (a *app) backgroundStatus() string {
	for _, d := range a.jobs {
		if d.background && !d.job.done {
			return d.title
		}
	}
	return ""
}

// runSteps runs steps in one dialog, stopping at the first that fails.
func (a *app) runSteps(title string, steps []step, after func(err error)) {
	a.runSession(title, newSession(), steps, after)
}

// runSession is runSteps with the steps' runs logged as session, one
// already begun by an earlier dialog of the same flow.
func (a *app) runSession(title, session string, steps []step, after func(err error)) {
	j := &job{steps: steps, after: after, notify: make(chan error, 1), session: session}
	d := &dialog{title: title, job: j}
	a.openDialog(d)
	a.jobs = append(a.jobs, d)
	a.startStep(d)
}

// startStep starts d's current step, or ends the job past the last.
func (a *app) startStep(d *dialog) {
	j := d.job
	if j.cur >= len(j.steps) {
		a.jobDone(d)
		return
	}
	st := j.steps[j.cur]
	stop := dialogButton{label: "Stop", keep: true, fn: func() {
		if j.done {
			return
		}
		j.stopped = true
		if j.cmd != nil && j.cmd.Process != nil {
			j.cmd.Process.Kill()
		} else {
			j.notify <- errors.New("stopped")
		}
	}}
	if st.prompt != "" {
		j.waiting = true
		d.lines = []string{st.prompt}
		j.Write([]byte("\n(waiting for you)\n"))
		d.buttons = []dialogButton{stop, {label: "Continue", style: btnAccent, keep: true, fn: func() {
			j.waiting = false
			j.notify <- nil
		}}}
		return
	}
	d.buttons = []dialogButton{a.copyAll(d), stop}
	if st.late != nil {
		args, err := st.late()
		if err != nil {
			j.Write([]byte(err.Error() + "\n"))
			j.notify <- err
			return
		}
		st.args, j.steps[j.cur].args = args, args
	}
	exe, err := a.exe()
	if err != nil {
		j.notify <- err
		return
	}
	line := commandLine(st.args)
	d.lines = []string{line}
	if len(j.steps) > 1 {
		j.Write([]byte("\n$ " + line + "\n"))
	}
	cmd := exec.Command(exe, st.args...)
	cmd.Env = append(append(os.Environ(), runlog.SessionEnv+"="+j.session), st.env...)
	hideConsole(cmd)
	cmd.Stdout, cmd.Stderr = j, j
	j.cmd = cmd
	if err := cmd.Start(); err != nil {
		j.Write([]byte(err.Error() + "\n"))
		j.notify <- err
		return
	}
	go func() { j.notify <- cmd.Wait() }()
}

// pollJobs moves the jobs on whose step ended.
func (a *app) pollJobs() {
	keep := a.jobs[:0]
	for _, d := range a.jobs {
		j := d.job
		select {
		case err := <-j.notify:
			j.cmd = nil
			if err != nil || j.stopped {
				j.err = err
				a.jobDone(d)
				continue
			}
			j.cur++
			a.startStep(d)
			if !j.done {
				keep = append(keep, d)
			}
		default:
			keep = append(keep, d)
		}
	}
	a.jobs = keep
}

func (a *app) jobDone(d *dialog) {
	j := d.job
	if j.done {
		return
	}
	j.done, j.waiting = true, false
	if j.stopped {
		j.err = errors.New("stopped")
	}
	d.buttons = []dialogButton{a.copyAll(d), {label: "Close", style: btnAccent}}
	if j.err == nil {
		for _, s := range j.steps {
			a.warmInfo(s.args)
		}
	}
	if j.after != nil {
		j.after(j.err)
	}
	if d.background {
		if j.err != nil {
			a.openDialog(d) // failed: its output says why
		} else if d.bgDone != "" {
			a.say(d.bgDone, false)
		}
		// The next waiting on the same key.
		for i, w := range a.bgWaiting {
			if w.key == d.bgKey {
				a.bgWaiting = append(a.bgWaiting[:i], a.bgWaiting[i+1:]...)
				defer a.runBackground(w.title, w.key, w.done, w.args, w.after)
				break
			}
		}
	}
	a.readLogs() // the command may have recorded a run
	a.rescanStorage()
	a.dirty = true
}

// newSession names a new flow's runs, as runlog names a session: when
// it started.
func newSession() string { return runlog.NewSession(time.Now()) }

// commandLine is args as one would type them.
func commandLine(args []string) string {
	parts := []string{"doszer"}
	for _, s := range args {
		if s == "" || strings.ContainsAny(s, " '\"&()") {
			s = `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

// drive is an optical drive.
type drive struct {
	path   string // E: or /dev/sg1, as dump --drive takes it
	label  string // the disc's label (Windows) or the drive's model (Linux)
	disc   bool   // a disc is in (Windows; Linux can't tell)
	floppy bool   // a floppy drive: dump --floppy
}

// File kinds pickFile asks for.
const (
	fileDisc    = iota // a CUE sheet or a zip of one
	fileArchive        // a .dosz or .dosp
	fileIcon           // an ICO file, an image, or a Windows program to take one from
	fileCork           // a Cork manifest (.toml)
	filePad            // a gamepad mapping: a manifest, PADMAP.DBP, DOS.YML or an archive holding them
)

// copyAll is a job dialog's Copy button: its command lines and output,
// to paste when asking for help.
func (a *app) copyAll(d *dialog) dialogButton {
	return dialogButton{label: "Copy", keep: true, fn: func() {
		a.copyText(d.title + "\n" + strings.Join(d.job.lines(), "\n"))
	}}
}
