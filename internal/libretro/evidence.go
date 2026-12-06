package libretro

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"image/png"
	"strings"
	"time"
	"unsafe"

	"github.com/DemiCloud/doszer/internal/runlog"
	"github.com/DemiCloud/doszer/internal/status"
)

// What a session keeps for whoever has to work out how it ended, saved
// into the run's folder when it ends: the last screens, and the keys
// and buttons pressed. Nothing is kept unless a run is being recorded.
const (
	evidenceFrames   = 8                 // screens kept, besides the last
	evidenceInterval = 2 * time.Second   // between kept screens
	evidenceInput    = 4000              // input lines kept
	evidenceName     = "frame-%02ds.png" // seconds before the end
)

const (
	manualMax     = 4 // hand-kept states: the newest
	stateInterval = 15 * time.Second
	stateMax      = 256 << 20 // bytes of one save state kept
)

type shot struct {
	at          time.Time
	pix         []byte
	w, h, pitch int
	frame       int
}

type evidence struct {
	ring  []shot
	last  shot
	taken time.Time
	input []string
	begun time.Time

	manual    [][]byte  // states kept by hand (Ctrl+F7), oldest first
	states    [2][]byte // the last two save states, older first
	stateAt   time.Time
	stateGave bool // the core refused once; not asked again
}

func (e *evidence) copyOf(pix []byte, w, h, pitch, frame int) shot {
	return shot{time.Now(), append([]byte(nil), pix[:pitch*h]...), w, h, pitch, frame}
}

// frame notes a frame the core drew.
func (e *evidence) frame(pix []byte, w, h, pitch, frame int) {
	if !runlog.Active() {
		return
	}
	if e.begun.IsZero() {
		e.begun = time.Now()
	}
	e.last = e.copyOf(pix, w, h, pitch, frame)
	if time.Since(e.taken) >= evidenceInterval {
		e.taken = time.Now()
		if n := len(e.ring); n > 0 && e.ring[n-1].w == w && e.ring[n-1].h == h && bytes.Equal(e.ring[n-1].pix, e.last.pix) {
			e.ring[n-1].at = e.last.at // the same screen, still: kept once, as of its last sight
			return
		}
		e.ring = append(e.ring, e.last)
		if len(e.ring) > evidenceFrames {
			e.ring = e.ring[1:]
		}
	}
}

// key and button note input, with the frame it came in.
func (e *evidence) note(frame int, format string, args ...any) {
	if !runlog.Active() {
		return
	}
	if e.begun.IsZero() {
		e.begun = time.Now()
	}
	line := fmt.Sprintf("%8.3fs frame %-7d %s", time.Since(e.begun).Seconds(), frame, fmt.Sprintf(format, args...))
	e.input = append(e.input, line)
	if len(e.input) > evidenceInput {
		e.input = e.input[len(e.input)-evidenceInput:]
	}
}

// state asks the core for a save state; nil if it can't or won't.
func (e *evidence) state() []byte {
	if core.serializeSize == nil || core.serialize == nil {
		return nil
	}
	n := core.serializeSize()
	if n == 0 || n > stateMax {
		return nil
	}
	buf := make([]byte, n)
	if !core.serialize(unsafe.Pointer(&buf[0]), n) {
		return nil
	}
	return buf
}

// keep is a save state asked for by hand, kept as the session ends.
func (e *evidence) keep(frame int) {
	if !runlog.Active() {
		status.Printf(runlog.Stderr, "[WARN] state: no run is being recorded\n")
		return
	}
	buf := e.state()
	if buf == nil {
		status.Printf(runlog.Stderr, "[WARN] state: the core would not save one\n")
		return
	}
	e.manual = append(e.manual, buf)
	if len(e.manual) > manualMax {
		e.manual = e.manual[1:]
	}
	e.note(frame, "state kept by hand")
	runlog.CoreLog(fmt.Sprintf("[doszer] frame %d: state kept by hand", frame))
	status.Printf(runlog.Stderr, "State kept: it goes to the run's log folder when the session ends\n")
}

// snapshot keeps a save state of the core every stateInterval, the last
// two, so a session that dies can be resumed a few seconds before. The
// core can refuse (some moments aren't serializable) and a state past
// stateMax isn't kept; either is noted in core.log once.
func (e *evidence) snapshot(frame int) {
	if !runlog.Active() || core.serializeSize == nil || core.serialize == nil || e.stateGave {
		return
	}
	if e.stateAt.IsZero() {
		e.stateAt = time.Now()
	}
	if time.Since(e.stateAt) < stateInterval {
		return
	}
	e.stateAt = time.Now()
	if n := core.serializeSize(); n == 0 || n > stateMax {
		runlog.CoreLog(fmt.Sprintf("[doszer] no save state kept: the core needs %d bytes", n))
		e.stateGave = true
		return
	}
	t := time.Now()
	buf := e.state()
	if buf == nil {
		runlog.CoreLog(fmt.Sprintf("[doszer] frame %d: the core refused a save state", frame))
		return
	}
	if e.states[0] == nil && e.states[1] == nil {
		runlog.CoreLog(fmt.Sprintf("[doszer] save states: %d bytes, %s each", len(buf), time.Since(t).Round(time.Millisecond)))
	}
	e.states[0], e.states[1] = e.states[1], buf
	// Written as kept, so a session that dies hard still leaves them.
	e.save()
}

// save writes the kept screens and input into the run's folder.
func (e *evidence) save() {
	if !runlog.Active() {
		return
	}
	put := func(name string, s shot) {
		var b bytes.Buffer
		if png.Encode(&b, frameImage(s.pix, s.w, s.h, s.pitch)) == nil {
			runlog.Attach(name, b.Bytes())
		}
	}
	if e.last.pix != nil {
		put("frame-last.png", e.last)
		for _, s := range e.ring {
			if d := int(e.last.at.Sub(s.at).Seconds() + 0.5); d > 0 {
				put(fmt.Sprintf(evidenceName, d), s)
			}
		}
	}
	gz := func(name string, st []byte) {
		var b bytes.Buffer
		z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
		z.Write(st)
		if z.Close() == nil {
			runlog.Attach(name, b.Bytes())
		}
	}
	for i, name := range []string{"state-before.state.gz", "state-last.state.gz"} {
		if st := e.states[i]; st != nil {
			gz(name, st)
		}
	}
	for i, st := range e.manual {
		gz(fmt.Sprintf("state-kept-%d.state.gz", i+1), st)
	}
	if len(e.input) > 0 {
		runlog.Attach("input.log", []byte(strings.Join(e.input, "\n")+"\n"))
	}
}
