// Package libretro hosts a libretro core in doszer's own process: the
// built-in frontend `install` runs DOSBox Pure under. It loads the core
// and SDL2 at run time through purego (no cgo), answers the core's
// environment calls itself - directories, core options, a directory-only
// VFS - and shows the core's frames in an SDL window, with keyboard,
// mouse and audio.
//
// Only what DOSBox Pure asks of a frontend is implemented (DOSBox Pure
// 1.0 Preview 8, dosbox_pure_libretro.cpp; libretro.h from its
// libretro-common). One core runs per process: libretro's callbacks carry
// no context, so the running core's state is a package variable.
package libretro

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/DemiCloud/doszer/internal/dl"
	"github.com/DemiCloud/doszer/internal/gamepad"
	"github.com/DemiCloud/doszer/internal/inputscript"
	"github.com/DemiCloud/doszer/internal/runlog"
	"github.com/DemiCloud/doszer/internal/sdl"
)

// Config is one run of a core.
type Config struct {
	Core      string            // the core library
	SDL       []string          // SDL2 libraries to load, in order, the last SDL2 itself; empty for the system's
	Content   string            // content to load
	SystemDir string            // RETRO_ENVIRONMENT_GET_SYSTEM_DIRECTORY
	SaveDir   string            // RETRO_ENVIRONMENT_GET_SAVE_DIRECTORY
	Options   map[string]string // core option values; any other option takes the core's default
	Title     string            // window title
	System    string            // what boots, shown in the status bar; empty shows none
	Frames    int               // stop after this many frames, unpaced unless Paced (tests); 0 runs until closed
	Paced     bool              // with Frames: run in real time, as a window does
	// Hidden runs without showing the window or opening audio: a session
	// nobody watches (prepare os's registry boot).
	Hidden bool
	// Timeout, if set, stops the session after this long in real time.
	// With Frames unpaced it is the limit that holds however fast the
	// host is: DOSBox Pure emulates on its own thread, so a frame waiting
	// on a slow disk passes with little emulated.
	Timeout time.Duration
	// Dropped, if set, makes the window take a file dropped on it: the
	// session stops and *Dropped is its path, for the caller to run it.
	Dropped *string
	// Closed, if set, is set to whether the core asked to close
	// (RETRO_ENVIRONMENT_SHUTDOWN): the session ended by itself, not at
	// Frames or by the window being closed.
	Closed *bool
	// ScreenshotDir is where Ctrl+F5 saves screenshots; empty for
	// Pictures/doszer in the home directory.
	ScreenshotDir string
	// OnFrame, if set, is called with each frame the core draws: XRGB8888
	// pixels, valid only during the call (tests: screenshots).
	OnFrame func(frame int, pix []byte, width, height, pitch int)
	// State, if set, is a save state (as a run keeps, plain or gzip) to
	// resume from after the first frame: the same content and options
	// are expected.
	State string
	// OnLog, if set, is called with each line of the core's log, every
	// level (tests: core.log).
	OnLog func(line string)
	// InputRecord, if set (or DOSZER_PROBE_INPUT_RECORD), is a file the
	// mouse is recorded to as lines "MS X Y B": decimal milliseconds
	// since the session began, the pointer in guest pixels, and the
	// button mask (1 left, 2 right, 4 middle). Unset, a recorded run
	// keeps it as CORK.INP in its folder.
	InputRecord string
	// Script, if set, is typed and clicked from startup, from the frame
	// loop (spec §5.14); the core's own run_input must not be used with it.
	Script []inputscript.Step
	// EndOnScript ends the session, as if the guest had shut down,
	// once Script is done.
	EndOnScript bool
}

// libretro.h constants used.
const (
	apiVersion = 1

	envShutdown                = 7
	envGetSystemDirectory      = 9
	envSetPixelFormat          = 10
	envSetInputDescriptors     = 11
	envSetKeyboardCallback     = 12
	envSetDiskControlInterface = 13
	envSetHWRender             = 14
	envGetVariable             = 15
	envSetVariables            = 16
	envGetVariableUpdate       = 17
	envSetSupportNoGame        = 18
	envGetLogInterface         = 27
	envGetSaveDirectory        = 31
	envSetSystemAVInfo         = 32
	envSetControllerInfo       = 35
	envSetMemoryMaps           = 36 | experimental
	envSetGeometry             = 37
	envSetSupportAchievements  = 42 | experimental
	envGetVFSInterface         = 45 | experimental
	envGetCoreOptionsVersion   = 52
	envSetCoreOptions          = 53
	envSetCoreOptionsDisplay   = 55
	envSetDiskControlExt       = 58
	envSetMessageExt           = 60
	envGetThrottleState        = 71 | experimental
	envSetCoreOptionsV2        = 67
	experimental               = 0x10000

	pixelFormatXRGB8888 = 1

	throttleNone        = 0 // RETRO_THROTTLE_NONE
	throttleFastForward = 2 // RETRO_THROTTLE_FAST_FORWARD

	deviceJoypad   = 1
	deviceMouse    = 2
	deviceKeyboard = 3
	deviceAnalog   = 5

	mouseX, mouseY, mouseLeft, mouseRight, mouseWheelUp, mouseWheelDown, mouseMiddle = 0, 1, 2, 3, 4, 5, 6

	logWarn = 2
)

// avInfo is struct retro_system_av_info.
type avInfo struct {
	geometry
	_          uint32
	FPS        float64
	SampleRate float64
}

// geometry is struct retro_game_geometry.
type geometry struct {
	BaseWidth, BaseHeight, MaxWidth, MaxHeight uint32
	Aspect                                     float32
}

// gameInfo is struct retro_game_info.
type gameInfo struct {
	Path *byte
	Data unsafe.Pointer
	Size uintptr
	Meta *byte
}

// core is the loaded core's API.
var core struct {
	apiVersion          func() uint32
	setEnvironment      func(uintptr)
	setVideoRefresh     func(uintptr)
	setAudioSample      func(uintptr)
	setAudioSampleBatch func(uintptr)
	setInputPoll        func(uintptr)
	setInputState       func(uintptr)
	init                func()
	deinit              func()
	getSystemAVInfo     func(*avInfo)
	loadGame            func(*gameInfo) bool
	unloadGame          func()
	run                 func()
	getSystemInfo       func(*systemInfo)
	serializeSize       func() uintptr                     // optional: nil if the core lacks it
	serialize           func(unsafe.Pointer, uintptr) bool // optional
	unserialize         func(unsafe.Pointer, uintptr) bool // optional
	machineInfo         func(*byte, uintptr) int32         // optional: doszer_machine, patch 0003
}

// systemInfo is struct retro_system_info.
type systemInfo struct {
	LibraryName, LibraryVersion, ValidExtensions *byte
	NeedFullpath, BlockExtract                   bool
}

// host is the running core's frontend state.
type host struct {
	sysDir, saveDir []byte
	options         map[string][]byte

	keyboard func(down bool, keycode, character uint32, mods uint16)
	quit     bool
	dropped  *string      // Config.Dropped
	shutdown bool         // the core asked to close
	pads     *gamepad.Set // controllers: port 1 the first connected

	av       avInfo
	window   uintptr
	title    string
	renderer uintptr
	texture  uintptr
	texW     uint32
	texH     uint32

	// prescale is the frame scaled up by whole pixels (nearest), drawn
	// to the window smoothed (linear) for the remaining fraction: sharp
	// pixels without uneven ones at any window size.
	prescale   uintptr
	preW, preH int32
	fullscreen bool
	lastDraw   time.Time

	fast    bool   // Alt+F12 held: run unpaced, without audio
	paused  bool   // Alt+Pause: the core doesn't run
	shot    bool   // Ctrl+F5: save the next frame
	shotDir string // where screenshots go
	name    string // content name, for screenshot file names
	audio   uint32

	keys                  [retrokLast]bool
	captured              bool
	blankCursor           uintptr // shown while captured
	defaultCursor         uintptr // the system's arrow, shown while not
	accX, accY, accWheel  int32
	posX, posY            float64  // the status bar's mouse position in game pixels
	view                  sdl.Rect // where the game image is drawn, in output pixels
	mouseX, mouseY, wheel int32
	buttons               [8]bool

	vfs vfsState

	disk diskControl // the core's disc swapping
	disc string      // the disc swapped in, for the title

	onFrame func(frame int, pix []byte, width, height, pitch int)
	ev      evidence // the last screens and the input, kept for the run's folder
	frame   int

	status statusBar

	abort *Abort // the core aborted; the window stays, the core isn't run again
	rec   *os.File
	recAt [3]int
	recMs time.Time
}

var h *host

// callbacks are created once: purego never frees them.
var callbacks struct {
	environment, videoRefresh, audioSample, audioSampleBatch, inputPoll, inputState, log uintptr
}

// Run loads cfg.Core, runs cfg.Content in a window until it is closed or
// the core shuts down, then unloads the content - which writes DOSBox
// Pure's save files - and the core.
func Run(cfg Config) error {
	if h != nil {
		return errors.New("libretro: a core is already running")
	}
	// The core and SDL are driven from one OS thread throughout.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := loadSDL(cfg.SDL); err != nil {
		return err
	}
	if err := loadCore(cfg.Core); err != nil {
		return err
	}
	runlog.Attach("core.txt", []byte(coreInfo(cfg)))
	if v := core.apiVersion(); v != apiVersion {
		return fmt.Errorf("%s: libretro API version %d, want %d", cfg.Core, v, apiVersion)
	}

	h = &host{
		sysDir:  cString(cfg.SystemDir),
		saveDir: cString(cfg.SaveDir),
		options: map[string][]byte{},
		onFrame: cfg.OnFrame,
		dropped: cfg.Dropped,
		shotDir: cfg.ScreenshotDir,
		name:    strings.TrimSuffix(filepath.Base(cfg.Content), filepath.Ext(cfg.Content)),
	}
	defer func() { h = nil }()
	for k, v := range cfg.Options {
		h.options[k] = cString(v)
	}
	var info systemInfo
	core.getSystemInfo(&info)
	h.status.core = "DOSBox Pure " + goString(info.LibraryVersion)
	h.status.system = cfg.System
	h.status.machine = machineText(cfg.Content, cfg.Options)
	registerCallbacks()
	watchReset(cfg.OnLog)
	progressReset()
	armFault()
	recPath := cmp.Or(cfg.InputRecord, os.Getenv("DOSZER_PROBE_INPUT_RECORD"))
	if dir := runlog.Dir(); recPath == "" && dir != "" {
		recPath = filepath.Join(dir, "CORK.INP")
	}
	if recPath != "" {
		f, err := os.Create(recPath)
		if err != nil {
			return err
		}
		defer f.Close()
		h.rec, h.recAt = f, [3]int{-1, -1, -1}
	}

	scr := newScript(cfg.Script)
	core.init()
	defer core.deinit()
	path := cString(cfg.Content)
	if !core.loadGame(&gameInfo{Path: &path[0]}) {
		return fmt.Errorf("DOSBox Pure could not load %s", cfg.Content)
	}
	defer core.unloadGame()
	core.getSystemAVInfo(&h.av)

	// Per-monitor DPI aware, so Windows doesn't stretch (and blur) the
	// window on a scaled display.
	sdl.SetHint("SDL_WINDOWS_DPI_AWARENESS", "permonitorv2")
	if sdl.Init(sdl.InitVideo|sdl.InitAudio|sdl.InitEvents) != 0 {
		return sdl.Error("SDL_Init")
	}
	defer sdl.Quit()
	h.pads = gamepad.Open()
	defer h.pads.Close()
	var usable sdl.Rect
	if sdl.GetDisplayUsableBounds(0, &usable) != 0 {
		usable = sdl.Rect{W: 1600, H: 1000}
	}
	// Room for the status bar below the game, in window coordinates.
	bar := int32(math.Round(barHeight * displayScale(0)))
	usable.H -= bar
	w, ht := windowSize(h.av.geometry, usable)
	ht += bar
	h.title = cfg.Title
	// Hidden until the renderer exists: an OpenGL renderer recreates a
	// window that wasn't made for it, which showed it twice.
	window := sdl.CreateWindow(h.title, sdl.WindowPosCentered, sdl.WindowPosCentered, w, ht, sdl.WindowHidden|sdl.WindowResizable|sdl.WindowAllowHighDPI)
	if window == 0 {
		return sdl.Error("SDL_CreateWindow")
	}
	defer sdl.DestroyWindow(window)
	h.window = window
	setIcon(window)
	if h.renderer = sdl.CreateRenderer(window, -1, sdl.RendererAccelerated); h.renderer == 0 {
		if h.renderer = sdl.CreateRenderer(window, -1, 0); h.renderer == 0 {
			return sdl.Error("SDL_CreateRenderer")
		}
	}
	defer sdl.DestroyRenderer(h.renderer)
	defer func() {
		h.status.clearTexts()
		for _, t := range []uintptr{h.texture, h.prescale} {
			if t != 0 {
				sdl.DestroyTexture(t)
			}
		}
	}()
	// The host cursor is hidden while the mouse is captured (the guest
	// draws its own) and shown while it isn't, so a released mouse can be
	// seen over the window. Hidden by a transparent cursor, not
	// SDL_ShowCursor: WSLg ignored the latter.
	var blank [8]byte
	h.blankCursor = sdl.CreateCursor(&blank[0], &blank[0], 8, 8, 0, 0)
	if h.blankCursor != 0 {
		defer sdl.FreeCursor(h.blankCursor)
	}
	h.defaultCursor = sdl.GetDefaultCursor()
	h.draw()
	if !cfg.Hidden {
		sdl.ShowWindow(window)
		h.openAudio()
	}
	defer func() {
		if h.audio != 0 {
			sdl.CloseAudioDevice(h.audio)
		}
	}()

	defer h.ev.save()
	next := time.Now()
	start := next
	for frame := 1; !h.quit; frame++ {
		if cfg.Timeout > 0 && time.Since(start) > cfg.Timeout {
			break
		}
		h.frame = frame
		curFrame.Store(int64(frame))
		var e sdl.Event
		for sdl.PollEvent(&e) != 0 {
			h.event(&e, window)
		}
		if h.quit {
			break
		}
		h.record(start)
		if h.paused || h.abort != nil {
			h.draw()
			time.Sleep(time.Second / 60)
			next = time.Now()
			continue
		}
		core.run()
		if a := watchAbort(frame); a != nil {
			h.abort = a
			runlog.CoreLog("[doszer] " + a.Error())
			runlog.Attach("crash.txt", []byte(a.Report()))
			runlog.Ended("DOSBox aborted: " + a.Message)
			// The session ends here, whatever happens to the window:
			// the evidence is written and the run marked failed now.
			h.ev.save()
			runlog.Finish(a)
			if cfg.Frames > 0 || cfg.Hidden || cfg.Timeout > 0 {
				break
			}
			// A window stays on the last screen, so it can be looked at;
			// closing it ends the session. Nothing restarts.
			fmt.Fprintf(runlog.Stderr, "[ERROR] %s\n", a.Error())
			continue
		}
		if frame == 1 && cfg.State != "" {
			if err := resume(cfg.State); err != nil {
				return err
			}
		}
		h.ev.snapshot(frame)
		h.status.counted(time.Now())
		if frame == probeSwapAt {
			h.nextDisc()
		}
		scr.tick(h, cmp.Or(h.av.FPS, 60))
		if cfg.EndOnScript && scr != nil && scr.done() {
			h.shutdown = true
			break
		}
		if probeKeys != nil {
			probeKeys(frame, func(key uint32, down bool) {
				if key < retrokLast {
					h.keys[key] = down
				}
				if h.keyboard != nil {
					h.keyboard(down, key, 0, 0)
				}
			})
		}
		if probeMouse != nil {
			probeMouse(frame, func(dx, dy int) { h.accX += int32(dx); h.accY += int32(dy) },
				func(i int, down bool) { h.buttons[i] = down })
		}
		// Fast-forward draws at most 60 frames a second: presenting
		// every one would cap the speed.
		if !h.fast || time.Since(h.lastDraw) >= time.Second/60 {
			h.draw()
			h.lastDraw = time.Now()
		}
		if cfg.Frames > 0 {
			if frame >= cfg.Frames {
				break
			}
			if !cfg.Paced {
				continue
			}
		}
		if h.fast {
			next = time.Now()
			continue
		}
		next = h.pace(next)
	}
	if cfg.Closed != nil {
		*cfg.Closed = h.shutdown
	}
	if h.abort != nil {
		return h.abort
	}
	return nil
}

// record appends the mouse, if it changed, to the input record file.
func (h *host) record(start time.Time) {
	if h.rec == nil || h.texW == 0 {
		return
	}
	mask := 0
	for i, bit := range [...]int{1: 1, 3: 2, 2: 4} {
		if bit != 0 && h.buttons[i] {
			mask |= bit
		}
	}
	cur := [3]int{int(math.Floor(h.posX)), int(math.Floor(h.posY)), mask}
	if cur == h.recAt {
		return
	}
	h.recAt = cur
	fmt.Fprintf(h.rec, "%d %d %d %d\n", time.Since(start).Milliseconds(), cur[0], cur[1], cur[2])
}

// LoadSDL loads SDL2 from libs (the system's libSDL2 when empty), for
// doszer's window as for Run.
func LoadSDL(libs []string) error { return loadSDL(libs) }

func loadSDL(libs []string) error {
	if len(libs) == 0 {
		libs = []string{"libSDL2-2.0.so.0"}
	}
	var handle uintptr
	for _, lib := range libs {
		var err error
		if handle, err = dl.Open(lib); err != nil {
			return fmt.Errorf("SDL2 (needed for the built-in frontend): %w", err)
		}
	}
	return sdl.Load(handle, dl.Sym)
}

// coreHandle is the loaded core's handle: on Windows its base address,
// what a crash's addresses are made relative to.
var coreHandle uintptr

func loadCore(path string) error {
	handle, err := dl.Open(path)
	if err != nil {
		return fmt.Errorf("DOSBox Pure core: %w", err)
	}
	coreHandle = handle
	for _, f := range []struct {
		ptr  any
		name string
	}{
		{&core.apiVersion, "retro_api_version"},
		{&core.setEnvironment, "retro_set_environment"},
		{&core.setVideoRefresh, "retro_set_video_refresh"},
		{&core.setAudioSample, "retro_set_audio_sample"},
		{&core.setAudioSampleBatch, "retro_set_audio_sample_batch"},
		{&core.setInputPoll, "retro_set_input_poll"},
		{&core.setInputState, "retro_set_input_state"},
		{&core.init, "retro_init"},
		{&core.deinit, "retro_deinit"},
		{&core.getSystemAVInfo, "retro_get_system_av_info"},
		{&core.loadGame, "retro_load_game"},
		{&core.unloadGame, "retro_unload_game"},
		{&core.run, "retro_run"},
		{&core.getSystemInfo, "retro_get_system_info"},
	} {
		p, err := dl.Sym(handle, f.name)
		if err != nil {
			return fmt.Errorf("%s: %s: %w", path, f.name, err)
		}
		purego.RegisterFunc(f.ptr, p)
	}
	for _, f := range []struct {
		ptr  any
		name string
	}{
		{&core.serializeSize, "retro_serialize_size"},
		{&core.serialize, "retro_serialize"},
		{&core.unserialize, "retro_unserialize"},
		{&core.machineInfo, "doszer_machine"},
	} {
		if p, err := dl.Sym(handle, f.name); err == nil {
			purego.RegisterFunc(f.ptr, p)
		}
	}
	return nil
}

func registerCallbacks() {
	c := &callbacks
	if c.environment == 0 {
		c.environment = purego.NewCallback(environment)
		c.videoRefresh = purego.NewCallback(videoRefresh)
		c.audioSample = purego.NewCallback(audioSample)
		c.audioSampleBatch = purego.NewCallback(audioSampleBatch)
		c.inputPoll = purego.NewCallback(inputPoll)
		c.inputState = purego.NewCallback(inputState)
		c.log = purego.NewCallback(logMessage)
		registerVFS()
	}
	core.setEnvironment(c.environment)
	core.setVideoRefresh(c.videoRefresh)
	core.setAudioSample(c.audioSample)
	core.setAudioSampleBatch(c.audioSampleBatch)
	core.setInputPoll(c.inputPoll)
	core.setInputState(c.inputState)
}

// windowSize is the window's starting size: the core's frame at its
// aspect ratio, at the largest whole multiple that fits 95% of the
// display's usable area, or shrunk to fit it.
func windowSize(g geometry, usable sdl.Rect) (int32, int32) {
	ht := int32(g.BaseHeight)
	if ht == 0 {
		ht = 480
	}
	w := int32(math.Round(float64(ht) * aspect(g, uint32(ht))))
	maxW, maxH := usable.W*95/100, usable.H*95/100
	if maxW <= 0 || maxH <= 0 {
		return w, ht
	}
	n := int32(1)
	for w*(n+1) <= maxW && ht*(n+1) <= maxH {
		n++
	}
	w, ht = w*n, ht*n
	if w > maxW || ht > maxH {
		r := fit(maxW, maxH, float64(w)/float64(ht))
		w, ht = r.W, r.H
	}
	return w, ht
}

// fit is the largest rectangle of aspect a centred in w x h.
func fit(w, h int32, a float64) sdl.Rect {
	fw, fh := w, int32(math.Round(float64(w)/a))
	if fh > h {
		fw, fh = int32(math.Round(float64(h)*a)), h
	}
	return sdl.Rect{X: (w - fw) / 2, Y: (h - fh) / 2, W: fw, H: fh}
}

// draw shows the current frame centred at the core's aspect ratio on
// black: scaled up by whole pixels into prescale, then to the window.
func (h *host) draw() {
	r := h.renderer
	sdl.SetRenderTarget(r, 0)
	sdl.SetRenderDrawColor(r, 0, 0, 0, 255)
	sdl.RenderClear(r)
	var ow, oh int32
	sdl.GetRendererOutputSize(r, &ow, &oh)
	bar := h.barPixels()
	if bar > 0 {
		h.drawBar(ow, oh, bar)
	}
	if h.texture != 0 {
		dst := fit(ow, oh-bar, aspect(h.av.geometry, h.texH))
		h.view = dst
		kx, ky := max(1, dst.W/int32(h.texW)), max(1, dst.H/int32(h.texH))
		pw, ph := int32(h.texW)*kx, int32(h.texH)*ky
		if h.prescale == 0 || pw != h.preW || ph != h.preH {
			if h.prescale != 0 {
				sdl.DestroyTexture(h.prescale)
			}
			h.prescale = sdl.CreateTexture(r, sdl.PixelFormatRGB888, sdl.TextureAccessTarget, pw, ph)
			if h.prescale != 0 {
				sdl.SetTextureScaleMode(h.prescale, sdl.ScaleModeLinear)
			}
			h.preW, h.preH = pw, ph
		}
		src := h.texture
		if h.prescale != 0 && sdl.SetRenderTarget(r, h.prescale) == 0 {
			sdl.RenderCopy(r, h.texture, nil, nil)
			sdl.SetRenderTarget(r, 0)
			src = h.prescale
		}
		sdl.RenderCopy(r, src, nil, unsafe.Pointer(&dst))
	}
	sdl.RenderPresent(r)
}

func aspect(g geometry, height uint32) float64 {
	if g.Aspect > 0 {
		return float64(g.Aspect)
	}
	if g.BaseWidth > 0 && height > 0 {
		return float64(g.BaseWidth) / float64(height)
	}
	return 4.0 / 3
}

// openAudio opens an audio device at the core's sample rate; without one
// the session runs silent.
func (h *host) openAudio() {
	if h.av.SampleRate <= 0 {
		return
	}
	want := sdl.AudioSpec{Freq: int32(math.Round(h.av.SampleRate)), Format: sdl.AudioS16LSB, Channels: 2, Samples: 1024}
	var got sdl.AudioSpec
	if h.audio = sdl.OpenAudioDevice(nil, 0, &want, &got, 0); h.audio != 0 {
		sdl.PauseAudioDevice(h.audio, 0)
	}
}

// pace holds each frame to the core's frame rate: by the audio queue when
// there is audio (the device consumes it at exactly the core's sample
// rate), else by the clock.
func (h *host) pace(next time.Time) time.Time {
	fps := h.av.FPS
	if fps <= 0 {
		fps = 60
	}
	frame := time.Duration(float64(time.Second) / fps)
	if h.audio != 0 {
		// About three frames of audio queued: enough not to underrun.
		target := uint32(h.av.SampleRate * 4 * 3 / fps)
		for !h.quit && sdl.GetQueuedAudioSize(h.audio) > target {
			time.Sleep(time.Millisecond)
		}
		return time.Now()
	}
	next = next.Add(frame)
	if d := time.Until(next); d > 0 {
		time.Sleep(d)
	} else if d < -frame*5 {
		next = time.Now() // fell far behind: don't rush to catch up
	}
	return next
}

// environment is retro_environment_t.
func environment(cmd uint32, data unsafe.Pointer) uintptr {
	switch cmd {
	case envGetSystemDirectory:
		*(**byte)(data) = &h.sysDir[0]
	case envGetSaveDirectory:
		*(**byte)(data) = &h.saveDir[0]
	case envSetPixelFormat:
		return boolResult(*(*int32)(data) == pixelFormatXRGB8888)
	case envGetVariable:
		v := (*[2]*byte)(data) // struct retro_variable { key, value }
		val, ok := h.options[goString(v[0])]
		if !ok {
			v[1] = nil
			return 0
		}
		v[1] = &val[0]
	case envGetVariableUpdate:
		*(*bool)(data) = false
	case envGetCoreOptionsVersion:
		*(*uint32)(data) = 2
	case envSetVariables, envSetCoreOptions, envSetCoreOptionsV2, envSetCoreOptionsDisplay:
		// Accepted and ignored: an option not in Config.Options reads
		// as unset, and the core uses its default.
	case envSetKeyboardCallback:
		fn := *(*uintptr)(data) // struct retro_keyboard_callback { callback }
		purego.RegisterFunc(&h.keyboard, fn)
	case envShutdown:
		runlog.CoreLog("[doszer] the core asked to shut down (RETRO_ENVIRONMENT_SHUTDOWN)")
		runlog.Ended("the core asked to shut down")
		h.quit, h.shutdown = true, true
	case envGetLogInterface:
		*(*uintptr)(data) = callbacks.log
	case envGetVFSInterface:
		info := (*struct {
			Version uint32
			Iface   unsafe.Pointer
		})(data)
		if info.Version > 3 {
			return 0
		}
		info.Version, info.Iface = 3, unsafe.Pointer(&vfsTable[0])
	case envSetSystemAVInfo:
		h.av = *(*avInfo)(data)
	case envSetGeometry:
		h.av.geometry = *(*geometry)(data)
		h.texW, h.texH = 0, 0 // re-derive the logical size
	case envSetDiskControlInterface:
		h.setDiskControl(data, false)
	case envSetDiskControlExt:
		h.setDiskControl(data, true)
	case envSetMessageExt:
		h.message(data)
	case envGetThrottleState:
		// Told it is fast-forwarding, the core skips up to 8 of 9
		// frames' rendering and stops throttling its cycles
		// (dosbox_pure_libretro.cpp, DBP_NeedFrameSkip, retro_run).
		t := (*struct {
			Mode uint32
			Rate float32
		})(data)
		if h.fast {
			t.Mode, t.Rate = throttleFastForward, 0
		} else {
			t.Mode, t.Rate = throttleNone, float32(h.av.FPS)
		}
	case envSetSupportNoGame, envSetSupportAchievements, envSetInputDescriptors, envSetControllerInfo,
		envSetMemoryMaps:
		// Accepted, nothing to do.
	case envSetHWRender:
		return 0 // software rendering only
	default:
		return 0
	}
	return 1
}

// logMessage is retro_log_printf_t. It is variadic in C: the level and
// format arrive like any first two arguments, and the words after them
// are the format's arguments as far as the format asks (cFormat). Only
// warnings and errors are shown.
func logMessage(level uint32, format unsafe.Pointer, a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12 uintptr) uintptr {
	msg := cFormat(goString((*byte)(format)), []uintptr{a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12})
	line := fmt.Sprintf("[%d] %s", level, msg)
	runlog.CoreLog(coreStamp() + line) // kept for a crash, whatever the level
	watchLine(line)
	if note := coreProgress(msg); note != "" {
		runlog.Note(note)
	}
	if level >= logWarn {
		fmt.Fprintf(runlog.Stderr, "[DOSBox Pure] %s", msg)
	}
	return 0
}

// videoRefresh is retro_video_refresh_t: frames are XRGB8888, SDL's RGB888.
func videoRefresh(data unsafe.Pointer, width, height uint32, pitch uintptr) uintptr {
	if data == nil || width == 0 || height == 0 {
		return 0 // the previous frame again
	}
	if width != h.texW || height != h.texH {
		if h.texture != 0 {
			sdl.DestroyTexture(h.texture)
		}
		h.texture = sdl.CreateTexture(h.renderer, sdl.PixelFormatRGB888, sdl.TextureAccessStreaming, int32(width), int32(height))
		if h.texture != 0 {
			sdl.SetTextureScaleMode(h.texture, sdl.ScaleModeNearest)
		}
		h.texW, h.texH = width, height
	}
	if watchCrashed() {
		return 0 // the core's shut-down screen: keep the last real one
	}
	if h.texture != 0 {
		sdl.UpdateTexture(h.texture, nil, data, int32(pitch))
	}
	h.ev.frame(unsafe.Slice((*byte)(data), int(pitch)*int(height)), int(width), int(height), int(pitch), h.frame)
	if h.onFrame != nil {
		h.onFrame(h.frame, unsafe.Slice((*byte)(data), int(pitch)*int(height)), int(width), int(height), int(pitch))
	}
	if h.shot {
		h.shot = false
		h.saveScreenshot(unsafe.Slice((*byte)(data), int(pitch)*int(height)), int(width), int(height), int(pitch))
	}
	return 0
}

func audioSample(left, right int16) uintptr {
	s := [2]int16{left, right}
	audioSampleBatch(unsafe.Pointer(&s[0]), 1)
	return 0
}

// audioSampleBatch is retro_audio_sample_batch_t: interleaved stereo
// 16-bit frames. Audio far ahead of the device (the core can run faster
// than real time when the window can't keep up) is dropped.
func audioSampleBatch(data unsafe.Pointer, frames uintptr) uintptr {
	if h.audio != 0 && !h.fast && frames > 0 && sdl.GetQueuedAudioSize(h.audio) < uint32(h.av.SampleRate*4/2) {
		sdl.QueueAudio(h.audio, data, uint32(frames*4))
	}
	return frames
}

// inputPoll is retro_input_poll_t: the frame's mouse movement is what
// accumulated since the last poll.
func inputPoll() uintptr {
	h.mouseX, h.mouseY, h.wheel = h.accX, h.accY, h.accWheel
	h.accX, h.accY, h.accWheel = 0, 0, 0
	return 0
}

// inputState is retro_input_state_t: the keyboard and the mouse (port
// 1), and a controller per port, as the RetroPad (DOSBox Pure asks a
// port's joypad buttons, its sticks, and its triggers as analog buttons:
// dosbox_pure_libretro.cpp, retro_run).
func inputState(port, device, index, id uint32) uintptr {
	switch device & 0xFF {
	case deviceJoypad:
		if p := h.pads.Port(int(port)); p != nil && p.RetroButton(id) {
			return 1
		}
		return 0
	case deviceAnalog:
		if p := h.pads.Port(int(port)); p != nil {
			return uintptr(uint16(p.RetroAnalog(index, id)))
		}
		return 0
	}
	if port != 0 {
		return 0
	}
	var v int16
	switch device & 0xFF {
	case deviceKeyboard:
		if id < retrokLast && h.keys[id] {
			v = 1
		}
	case deviceMouse:
		switch id {
		case mouseX:
			v = int16(h.mouseX)
		case mouseY:
			v = int16(h.mouseY)
		case mouseLeft:
			v = b2i(h.buttons[1])
		case mouseMiddle:
			v = b2i(h.buttons[2])
		case mouseRight:
			v = b2i(h.buttons[3])
		case mouseWheelUp:
			v = b2i(h.wheel > 0)
		case mouseWheelDown:
			v = b2i(h.wheel < 0)
		}
	}
	return uintptr(uint16(v))
}

// event handles one SDL event. Clicking the window captures the mouse
// (relative mode); Ctrl+F10 or leaving the window releases it.
func (h *host) event(e *sdl.Event, window uintptr) {
	if h.pads.Event(e) {
		return
	}
	switch e.Type() {
	case sdl.EventQuit:
		runlog.CoreLog("[doszer] the window was closed")
		runlog.Ended("the window was closed")
		h.quit = true
	case sdl.EventDropFile:
		if p := e.DropFile(); h.dropped != nil && p != "" {
			*h.dropped = p
			h.quit = true
		}
	case sdl.EventWindow:
		if e.WindowEvent() == sdl.WindowEventFocusLost {
			h.capture(false)
			h.fast = false
		}
	case sdl.EventKeyDown, sdl.EventKeyUp:
		scancode, mod, repeat := e.Key()
		down := e.Type() == sdl.EventKeyDown
		if repeat {
			return
		}
		key := retrokFromScancode(scancode)
		h.ev.note(h.frame, "key %d %s", scancode, map[bool]string{true: "down", false: "up"}[down])
		if key == retrokReturn && mod&sdl.KmodAlt != 0 {
			if down {
				h.toggleFullscreen()
			}
			return
		}
		// Alt+F12 held fast-forwards (DOSBox's speed unlock key); F12's
		// release ends it whatever the modifiers.
		if key == retrokF12 && (mod&sdl.KmodAlt != 0 || h.fast) {
			h.fast = down
			return
		}
		// Alt+Pause pauses and resumes (DOSBox's key), releasing the
		// mouse. Paused, keys go nowhere but releases, so none stick.
		if key == retrokPause && mod&sdl.KmodAlt != 0 {
			if down {
				h.setPaused(!h.paused)
			}
			return
		}
		if h.paused && down {
			return
		}
		// Ctrl+F5 saves a screenshot (DOSBox's key).
		if key == retrokF5 && mod&sdl.KmodCtrl != 0 {
			if down {
				h.shot = true
			}
			return
		}
		// Ctrl+F7 keeps a save state in the run's folder, for a bug that
		// is a few steps from here.
		if key == retrokF7 && mod&sdl.KmodCtrl != 0 {
			if down {
				h.ev.keep(h.frame)
			}
			return
		}
		if key == retrokF4 && mod&sdl.KmodCtrl != 0 {
			if down {
				h.nextDisc()
			}
			return
		}
		if key == retrokF10 && mod&sdl.KmodCtrl != 0 {
			if down {
				h.capture(false)
			}
			return
		}
		if key == 0 || key >= retrokLast {
			return
		}
		h.keys[key] = down
		if h.keyboard != nil {
			h.keyboard(down, key, 0, retroMods(mod))
		}
	case sdl.EventMouseMotion:
		if h.captured {
			x, y := e.Motion()
			h.accX += x
			h.accY += y
			if k := h.guestPerWindow(); k > 0 {
				h.posX = min(max(h.posX+float64(x)*k, 0), float64(h.texW)-1)
				h.posY = min(max(h.posY+float64(y)*k, 0), float64(h.texH)-1)
			}
		} else {
			h.posX, h.posY = h.guestAt(e.MouseXY())
		}
	case sdl.EventMouseButtonDown, sdl.EventMouseButtonUp:
		down := e.Type() == sdl.EventMouseButtonDown
		if down && !h.captured {
			if !h.paused {
				h.capture(true)
			}
			return
		}
		if b := e.Button(); int(b) < len(h.buttons) {
			h.ev.note(h.frame, "mouse button %d %s at %d,%d", b, map[bool]string{true: "down", false: "up"}[down], int(math.Floor(h.posX)), int(math.Floor(h.posY)))
			h.buttons[b] = down
		}
	case sdl.EventMouseWheel:
		h.accWheel += e.Wheel()
	}
}

// setPaused pauses or resumes the session: the core stops running,
// queued audio is dropped, the mouse is released, and the title says so.
func (h *host) setPaused(on bool) {
	h.paused = on
	h.fast = false
	h.status.reset()
	if on {
		h.capture(false)
		if h.audio != 0 {
			sdl.ClearQueuedAudio(h.audio)
		}
	}
	h.setTitle()
}

// toggleFullscreen switches between the window and borderless
// fullscreen on its display (Alt+Enter).
func (h *host) toggleFullscreen() {
	var flags uint32
	if !h.fullscreen {
		flags = sdl.WindowFullscreenDesktop
	}
	if sdl.SetWindowFullscreen(h.window, flags) == 0 {
		h.fullscreen = !h.fullscreen
	}
}

func (h *host) capture(on bool) {
	if on == h.captured {
		return
	}
	h.captured = on
	sdl.SetRelativeMouseMode(on)
	h.showCursor(!on)
	if !on {
		h.buttons = [8]bool{}
	}
}

// showCursor shows the system's arrow over the window, or hides it.
func (h *host) showCursor(show bool) {
	c := h.blankCursor
	if show {
		c = h.defaultCursor
	}
	if c != 0 {
		sdl.SetCursor(c)
		return
	}
	if show {
		sdl.ShowCursor(1)
	} else {
		sdl.ShowCursor(0)
	}
}

// retroMods converts SDL modifier bits to libretro's RETROKMOD_*.
func retroMods(m uint16) uint16 {
	var r uint16
	for _, b := range []struct{ sdl, retro uint16 }{
		{sdl.KmodShift, 0x01}, {sdl.KmodCtrl, 0x02}, {sdl.KmodAlt, 0x04}, {sdl.KmodGUI, 0x08},
		{sdl.KmodNum, 0x10}, {sdl.KmodCaps, 0x20}, {sdl.KmodScroll, 0x40},
	} {
		if m&b.sdl != 0 {
			r |= b.retro
		}
	}
	return r
}

func boolResult(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func b2i(b bool) int16 {
	if b {
		return 1
	}
	return 0
}

// cString is s NUL-terminated, for the core. It must stay referenced while
// the core may read it.
func cString(s string) []byte {
	return append([]byte(s), 0)
}

// goString copies a NUL-terminated string from the core.
func goString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// message prints a core notification (RETRO_ENVIRONMENT_SET_MESSAGE_EXT)
// of warning or error level to standard error, where a doszer command's
// transcript keeps it: DOSBox Pure reports "Error in DOS.YML" or
// "Corrupt gamepad mapping data" this way (dosbox_pure_libretro.cpp,
// emuthread_notify), and only logs it when a frontend refuses it.
// struct retro_message_ext { const char *msg; unsigned duration, priority;
// enum retro_log_level level; ... }.
func (h *host) message(data unsafe.Pointer) {
	type messageExt struct {
		msg                *byte
		duration, priority uint32
		level              int32
	}
	m := (*messageExt)(data)
	if m.msg == nil || m.level < logWarn {
		return
	}
	watchNotify(goString(m.msg))
	fmt.Fprintf(os.Stderr, "DOSBox Pure: %s\n", goString(m.msg))
}

// guestPerWindow is game pixels per window unit, 0 before the first frame.
func (h *host) guestPerWindow() float64 {
	var ww, wh, ow, oh int32
	sdl.GetWindowSize(h.window, &ww, &wh)
	sdl.GetRendererOutputSize(h.renderer, &ow, &oh)
	if ww <= 0 || h.view.W <= 0 || h.texW == 0 {
		return 0
	}
	return float64(ow) / float64(ww) * float64(h.texW) / float64(h.view.W)
}

// guestAt maps a window position to game pixels (negative or past the
// size outside the image).
func (h *host) guestAt(x, y int32) (float64, float64) {
	k := h.guestPerWindow()
	if k == 0 {
		return 0, 0
	}
	var ww, wh, ow, oh int32
	sdl.GetWindowSize(h.window, &ww, &wh)
	sdl.GetRendererOutputSize(h.renderer, &ow, &oh)
	r := float64(ow) / float64(ww)
	return (float64(x)*r - float64(h.view.X)) * float64(h.texW) / float64(h.view.W),
		(float64(y)*r - float64(h.view.Y)) * float64(h.texH) / float64(h.view.H)
}
