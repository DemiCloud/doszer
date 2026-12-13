package libretro

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/DemiCloud/doszer/internal/builtin"
)

// TestProbe runs real content headless and saves a screenshot every
// DOSZER_PROBE_EVERY frames (default 300, 5 seconds) to DOSZER_PROBE_OUT:
// a way to see what a game does without a window. Skipped unless
// DOSZER_PROBE_CONTENT is set; DOSZER_PROBE_SYSTEM is the system
// directory, DOSZER_PROBE_FRAMES how long to run (default 7200). Saves
// are kept in DOSZER_PROBE_OUT/saves. DOSZER_PROBE_SWAP is a frame
// after which to swap discs (Ctrl+F4), logging the disc then in the drive.
// DOSZER_PROBE_OUT/frames.txt describes each screenshot in text (lit
// share, colours, change since the last shot, a coarse brightness map).
// Every line the core logs goes to DOSZER_PROBE_OUT/core.log; if DOSBox
// itself aborts (an E_Exit) the run stops, the message, the frame and the
// last log lines go to crash.txt, and the test fails.
func TestProbe(t *testing.T) {
	content := os.Getenv("DOSZER_PROBE_CONTENT")
	if content == "" {
		t.Skip("DOSZER_PROBE_CONTENT not set")
	}
	out := os.Getenv("DOSZER_PROBE_OUT")
	every := envInt("DOSZER_PROBE_EVERY", 300)
	frames := envInt("DOSZER_PROBE_FRAMES", 7200)
	corePath, sdlLibs, err := builtin.Extract()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDL_VIDEODRIVER", "dummy")
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	saves := filepath.Join(out, "saves")
	if err := os.MkdirAll(saves, 0o755); err != nil {
		t.Fatal(err)
	}
	next := every
	ramdisk := os.Getenv("DOSZER_PROBE_RAMDISK") // dosbox_pure_bootos_ramdisk; default diff, to read C: back
	if ramdisk == "" {
		ramdisk = "diff"
	}
	last := 0
	probeSwapAt = envInt("DOSZER_PROBE_SWAP", 0)
	probeKeys = probeKeyScript(t, os.Getenv("DOSZER_PROBE_KEYS"))
	probeMouse = probeMouseScript(t, os.Getenv("DOSZER_PROBE_MOUSE"))
	defer func() {
		probeKeys, probeMouse = nil, nil
		if probeSwapAt != 0 {
			t.Logf("swapped at frame %d: %q", probeSwapAt, probeDisc)
		}
		probeSwapAt, probeDisc = 0, ""
	}()
	shots, err := os.Create(filepath.Join(out, "frames.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer shots.Close()
	var prevShot *image.NRGBA
	closed := false
	coreLog, err := os.Create(filepath.Join(out, "core.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer coreLog.Close()
	err = Run(Config{Core: corePath, SDL: sdlLibs, Content: content, SystemDir: os.Getenv("DOSZER_PROBE_SYSTEM"),
		SaveDir: saves, Title: "probe", Frames: frames, Paced: os.Getenv("DOSZER_PROBE_PACED") != "", Closed: &closed,
		OnLog:   func(line string) { fmt.Fprintln(coreLog, line) },
		Options: map[string]string{"dosbox_pure_menu_time": "0", "dosbox_pure_bootos_ramdisk": ramdisk},
		OnFrame: func(frame int, pix []byte, w, h, pitch int) {
			last = frame
			if frame < next {
				return
			}
			next = frame + every
			img := frameImage(pix, w, h, pitch)
			if err := writePNG(filepath.Join(out, fmt.Sprintf("%06d.png", frame)), img); err != nil {
				t.Error(err)
			}
			fmt.Fprint(shots, shotStats(frame, img, prevShot))
			prevShot = img
		}})
	if a := (*Abort)(nil); errors.As(err, &a) {
		// DOSBox died (an E_Exit), not the guest: keep what it said.
		os.WriteFile(filepath.Join(out, "crash.txt"), []byte(a.Report()), 0o644)
		t.Fatal(a)
	}
	if err != nil {
		t.Fatal(err)
	}
	// The core's own shutdown, not the last frame drawn: nothing is
	// drawn while DOS.YML's run_input types (ProcessAutoInput).
	if closed {
		t.Logf("the core closed the session (last frame drawn: %d)", last)
	} else {
		t.Logf("still running after %d frames", frames)
	}
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

// probeKeyScript parses DOSZER_PROBE_KEYS: space-separated FRAME:KEYS,
// KEYS comma-separated names (down, up, left, right, enter, esc, tab,
// space, bs, colon, or one character), each optionally *N; text=STRING
// types STRING. From FRAME on, one key is pressed and released per two
// frames (DOSZER_PROBE_HOLD frames held, default 1, then one released).
func probeKeyScript(t *testing.T, script string) func(int, func(uint32, bool)) {
	if script == "" {
		return nil
	}
	named := map[string][]uint32{"down": {274}, "up": {273}, "right": {275}, "left": {276},
		"enter": {13}, "esc": {27}, "tab": {9}, "space": {32}, "bs": {8}, "colon": {304, 59}}
	type press struct {
		frame int
		keys  []uint32 // held together: modifiers first
	}
	hold := envInt("DOSZER_PROBE_HOLD", 1)
	var queue []press
	for _, item := range strings.Fields(script) {
		f, spec, ok := strings.Cut(item, ":")
		frame, err := strconv.Atoi(f)
		if !ok || err != nil {
			t.Fatalf("DOSZER_PROBE_KEYS %q: want FRAME:KEYS", item)
		}
		var keys [][]uint32
		for _, tok := range strings.Split(spec, ",") {
			if text, ok := strings.CutPrefix(tok, "text="); ok {
				for _, c := range strings.ToLower(text) {
					if c == ':' {
						keys = append(keys, named["colon"])
					} else {
						keys = append(keys, []uint32{uint32(c)})
					}
				}
				continue
			}
			n := 1
			if name, count, ok := strings.Cut(tok, "*"); ok {
				tok = name
				n, _ = strconv.Atoi(count)
			}
			k, ok := named[tok]
			if !ok && len(tok) == 1 {
				k = []uint32{uint32(strings.ToLower(tok)[0])}
			} else if !ok {
				t.Fatalf("DOSZER_PROBE_KEYS: unknown key %q", tok)
			}
			for range n {
				keys = append(keys, k)
			}
		}
		for i, k := range keys {
			queue = append(queue, press{frame + (hold+1)*i, k})
		}
	}
	return func(frame int, pressKey func(uint32, bool)) {
		for _, p := range queue {
			switch frame {
			case p.frame:
				for _, k := range p.keys {
					pressKey(k, true)
				}
			case p.frame + hold:
				for i := len(p.keys) - 1; i >= 0; i-- {
					pressKey(p.keys[i], false)
				}
			}
		}
	}
}

// probeMouseScript parses DOSZER_PROBE_MOUSE: space-separated FRAME:DX,DY
// (a relative move at that frame) or FRAME:click (left button down at
// FRAME, up two frames later).
func probeMouseScript(t *testing.T, script string) func(int, func(int, int), func(int, bool)) {
	if script == "" {
		return nil
	}
	type act struct {
		frame, dx, dy int
		click         bool
	}
	var acts []act
	for _, item := range strings.Fields(script) {
		f, spec, ok := strings.Cut(item, ":")
		frame, err := strconv.Atoi(f)
		if !ok || err != nil {
			t.Fatalf("DOSZER_PROBE_MOUSE %q: want FRAME:DX,DY or FRAME:click", item)
		}
		if spec == "click" {
			acts = append(acts, act{frame: frame, click: true})
			continue
		}
		x, y, ok := strings.Cut(spec, ",")
		dx, e1 := strconv.Atoi(x)
		dy, e2 := strconv.Atoi(y)
		if !ok || e1 != nil || e2 != nil {
			t.Fatalf("DOSZER_PROBE_MOUSE %q: want FRAME:DX,DY or FRAME:click", item)
		}
		acts = append(acts, act{frame: frame, dx: dx, dy: dy})
	}
	return func(frame int, move func(int, int), button func(int, bool)) {
		for _, a := range acts {
			switch {
			case a.click && frame == a.frame:
				button(1, true)
			case a.click && frame == a.frame+2:
				button(1, false)
			case !a.click && frame == a.frame:
				move(a.dx, a.dy)
			}
		}
	}
}
