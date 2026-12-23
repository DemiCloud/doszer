// Package trace turns on call tracing for a game and reads back what it
// logged: the DOS calls the core records for any archive, plus Cork's own
// Win32 import trace when the archive is a Cork game.
package trace

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// File is the trace as the guest writes it, on C:.
const File = "TRACE.TXT"

// Seconds is Cork's watchdog when tracing: it ends the run after this long.
const Seconds = 25

var launch = regexp.MustCompile(`(?i)^\s*(START\s+/W\s+|WIN\s+)\S`)

// Instrument copies the archive src to dst with Cork's tracer on: a
// CORK.TRC beside the batch file (and CORK.SHT when shots, a list from
// ParseShots, is set, and CORK.INP when input, a scripted-mouse file, is
// not nil), and the last START or WIN line of
// WINDOWS.BAT writing to C:\TRACE.TXT. An archive with no WINDOWS.BAT
// isn't a Cork game: it is copied as it is and cork is false.
func Instrument(src, dst string, seconds int, shots string, input []byte) (cork bool, err error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return false, err
	}
	defer zr.Close()
	out, err := os.Create(dst)
	if err != nil {
		return false, err
	}
	zw := zip.NewWriter(out)
	found := false
	for _, f := range zr.File {
		switch strings.ToUpper(f.Name) {
		case "CORK.TRC", "CORK.SHT", "CORK.INP":
			continue
		case "WINDOWS.BAT":
			found = true
			rc, err := f.Open()
			if err != nil {
				out.Close()
				return false, err
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				out.Close()
				return false, err
			}
			w, err := zw.Create(f.Name)
			if err == nil {
				_, err = w.Write(redirect(data))
			}
			if err != nil {
				out.Close()
				return false, err
			}
			continue
		}
		if err := zw.Copy(f); err != nil {
			out.Close()
			return false, err
		}
	}
	if found {
		var w io.Writer
		if w, err = zw.Create("CORK.TRC"); err == nil {
			_, err = fmt.Fprintf(w, "%d", seconds)
		}
		if err == nil && shots != "" {
			if w, err = zw.Create("CORK.SHT"); err == nil {
				_, err = io.WriteString(w, shots)
			}
		}
		if err == nil && input != nil {
			if w, err = zw.Create("CORK.INP"); err == nil {
				_, err = w.Write(input)
			}
		}
	}
	if err == nil {
		err = zw.Close()
	}
	if err == nil {
		err = out.Close()
	} else {
		out.Close()
	}
	return found && err == nil, err
}

// redirect appends > C:\TRACE.TXT to the batch file's last launch line.
func redirect(bat []byte) []byte {
	lines := strings.Split(string(bat), "\n")
	last := -1
	for i, l := range lines {
		if launch.MatchString(l) {
			last = i
		}
	}
	if last < 0 {
		return bat
	}
	cr := ""
	l := lines[last]
	if strings.HasSuffix(l, "\r") {
		cr, l = "\r", strings.TrimSuffix(l, "\r")
	}
	if !strings.Contains(l, ">") {
		lines[last] = l + ` > C:\` + File + cr
	}
	return []byte(strings.Join(lines, "\n"))
}

// Read returns the trace a session left in saveDir (or below): name is the
// archive's file name without extension.
func Read(saveDir, name string) ([]byte, error) {
	var found string
	filepath.WalkDir(saveDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == name+".pure.zip" {
			found = p
		}
		return nil
	})
	if found == "" {
		return nil, errors.New("no saved C: drive to read the trace from")
	}
	zr, err := zip.OpenReader(found)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, File) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, errors.New("the game left no " + File + " (did it start?)")
}

// many is how often a call repeats before the summary counts it instead of
// listing it.
const many = 20

// Summary reduces a trace to what a person reads: each call's arguments in
// order with its tick, except calls made often (file reads, say), which
// are counted; and Cork's own messages.
// Cork's trace may be empty (a plain DOS game); core is the core's log, from
// which the DOS call lines come first.
func Summary(trace []byte, core string) string {
	var calls []struct{ name, line, tick string }
	count := map[string]int{}
	var notes []string
	tick, last := "", ""
	for _, l := range strings.Split(strings.ReplaceAll(string(trace), "\r", ""), "\n") {
		switch {
		case strings.HasPrefix(l, "T "):
			f := strings.Fields(l)
			if len(f) >= 3 {
				last, tick = f[1], f[2]
			}
		case strings.HasPrefix(l, "  "):
			name, _, _ := strings.Cut(strings.TrimSpace(l), "(")
			count[name]++
			calls = append(calls, struct{ name, line, tick string }{name, strings.TrimSpace(l), tick})
		case strings.HasPrefix(l, "["):
			notes = append(notes, tick+" "+l)
		case strings.HasPrefix(l, "EXIT") || strings.Contains(strings.ToLower(l), "fault") || strings.Contains(strings.ToLower(l), "unimplemented"):
			notes = append(notes, l)
		}
	}
	var b strings.Builder
	b.WriteString(dosCalls(core))
	for _, n := range notes {
		fmt.Fprintln(&b, n)
	}
	prev, run := "", 0
	flush := func() {
		if run > 1 {
			fmt.Fprintf(&b, "  (x%d)\n", run)
		}
	}
	for _, c := range calls {
		if count[c.name] > many {
			continue
		}
		if c.line == prev {
			run++
			continue
		}
		flush()
		prev, run = c.line, 1
		fmt.Fprintf(&b, "%s %s\n", c.tick, c.line)
	}
	flush()
	var busy []string
	for n, c := range count {
		if c > many {
			busy = append(busy, fmt.Sprintf("%s x%d", n, c))
		}
	}
	sort.Strings(busy)
	if len(busy) > 0 {
		fmt.Fprintf(&b, "often: %s\n", strings.Join(busy, ", "))
	}
	if last != "" {
		fmt.Fprintf(&b, "last call: %s %s\n", last, tick)
	}
	return b.String()
}

const dosTag = "[DOSZER TRACE] "

// dosCalls lists the DOS calls in the core's log, each distinct call once
// in order of first use, with a count when it repeats and failures marked.
func dosCalls(core string) string {
	var order []string
	count := map[string]int{}
	for _, l := range strings.Split(strings.ReplaceAll(core, "\r", ""), "\n") {
		_, call, ok := strings.Cut(l, dosTag)
		if !ok {
			continue
		}
		if count[call]++; count[call] == 1 {
			order = append(order, call)
		}
	}
	var b strings.Builder
	for _, c := range order {
		fmt.Fprintf(&b, "dos %s", c)
		if count[c] > 1 {
			fmt.Fprintf(&b, "  (x%d)", count[c])
		}
		b.WriteByte('\n')
	}
	return b.String()
}
