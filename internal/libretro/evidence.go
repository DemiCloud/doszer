package libretro

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/runlog"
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
	if len(e.input) > 0 {
		runlog.Attach("input.log", []byte(strings.Join(e.input, "\n")+"\n"))
	}
}
