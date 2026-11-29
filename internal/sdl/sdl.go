// Package sdl is the small part of SDL2 doszer's built-in frontend uses
// (internal/libretro): a window and renderer for the core's frames,
// keyboard and mouse events, and queued audio; and its window
// (internal/gui): filled rectangles, textures, text input. It loads SDL2 at run time
// through purego, so doszer itself builds without cgo: the system's
// libSDL2-2.0.so.0 on Linux, a given SDL2.dll on Windows.
package sdl

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Subsystems, window and renderer flags, pixel and audio formats (SDL.h,
// SDL_video.h, SDL_render.h, SDL_pixels.h, SDL_audio.h).
const (
	InitVideo  = 0x00000020
	InitAudio  = 0x00000010
	InitEvents = 0x00004000

	InitJoystick       = 0x00000200
	InitGameController = 0x00002000

	WindowPosCentered  = 0x2FFF0000
	WindowShown        = 0x00000004
	WindowHidden       = 0x00000008
	WindowResizable    = 0x00000020
	WindowBorderless   = 0x00000010
	WindowMaximized    = 0x00000080
	WindowAllowHighDPI = 0x00002000

	RendererAccelerated = 0x00000002

	WindowFullscreenDesktop = 0x00001001

	ScaleModeNearest = 0
	ScaleModeLinear  = 1

	PixelFormatRGB888      = 0x16161804 // XRGB8888, libretro's RETRO_PIXEL_FORMAT_XRGB8888
	PixelFormatABGR8888    = 0x16762004 // bytes R, G, B, A in memory on little-endian: Go's image.NRGBA
	TextureAccessStreaming = 1
	TextureAccessTarget    = 2

	AudioS16LSB = 0x8010
)

// Event types (SDL_events.h).
const (
	EventQuit            = 0x100
	EventWindow          = 0x200
	EventKeyDown         = 0x300
	EventKeyUp           = 0x301
	EventTextInput       = 0x303
	EventDropFile        = 0x1000
	EventMouseMotion     = 0x400
	EventMouseButtonDown = 0x401
	EventMouseButtonUp   = 0x402
	EventMouseWheel      = 0x403

	WindowEventFocusGained = 12
	WindowEventFocusLost   = 13
	WindowEventSizeChanged = 6

	BlendModeBlend = 1
)

// Modifier bits (SDL_keycode.h, SDL_Keymod).
const (
	KmodShift  = 0x0003
	KmodCtrl   = 0x00C0
	KmodAlt    = 0x0300
	KmodGUI    = 0x0C00
	KmodNum    = 0x1000
	KmodCaps   = 0x2000
	KmodScroll = 0x8000
)

// Event is SDL_Event: a 56-byte union, read through its accessors.
type Event [56]byte

func (e *Event) u32(off int) uint32 { return *(*uint32)(unsafe.Pointer(&e[off])) }
func (e *Event) i32(off int) int32  { return *(*int32)(unsafe.Pointer(&e[off])) }

// Type is the event's type.
func (e *Event) Type() uint32 { return e.u32(0) }

// WindowEvent is a window event's kind (SDL_WindowEvent.event).
func (e *Event) WindowEvent() uint8 { return e[12] }

// Key is a keyboard event's scancode, modifiers and whether it repeats
// (SDL_KeyboardEvent).
func (e *Event) Key() (scancode int32, mod uint16, repeat bool) {
	return e.i32(16), *(*uint16)(unsafe.Pointer(&e[24])), e[13] != 0
}

// Button is a mouse button event's button: 1 left, 2 middle, 3 right
// (SDL_MouseButtonEvent).
func (e *Event) Button() uint8 { return e[16] }

// Motion is a mouse motion event's relative movement (SDL_MouseMotionEvent).
func (e *Event) Motion() (xrel, yrel int32) { return e.i32(28), e.i32(32) }

// Wheel is a mouse wheel event's vertical movement (SDL_MouseWheelEvent).
func (e *Event) Wheel() int32 { return e.i32(20) }

// MouseXY is a mouse motion or button event's position in the window
// (SDL_MouseMotionEvent and SDL_MouseButtonEvent both keep x, y there).
func (e *Event) MouseXY() (x, y int32) { return e.i32(20), e.i32(24) }

// Clicks is a mouse button event's click count: 2 for a double click.
func (e *Event) Clicks() uint8 { return e[18] }

// DropFile is a drop event's file path (SDL_DropEvent.file, at 8), which
// it frees as SDL requires.
func (e *Event) DropFile() string {
	p := *(**byte)(unsafe.Pointer(&e[8]))
	if p == nil {
		return ""
	}
	defer Free(unsafe.Pointer(p))
	var b []byte
	for i := 0; i < 1<<16; i++ {
		c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}

// Game controller events (SDL_events.h) and their parts
// (SDL_ControllerAxisEvent, SDL_ControllerButtonEvent,
// SDL_ControllerDeviceEvent: which at 8, the axis or button at 12, an
// axis value at 16).
const (
	EventControllerAxisMotion   = 0x650
	EventControllerButtonDown   = 0x651
	EventControllerButtonUp     = 0x652
	EventControllerDeviceAdded  = 0x653
	EventControllerDeviceRemove = 0x654
)

// Which is a controller event's joystick: an instance ID, or, for
// EventControllerDeviceAdded, a device index.
func (e *Event) Which() int32 { return e.i32(8) }

// ControllerButton is a controller button event's button
// (SDL_GameControllerButton).
func (e *Event) ControllerButton() uint8 { return e[12] }

// ControllerAxis is a controller axis event's axis
// (SDL_GameControllerAxis) and value.
func (e *Event) ControllerAxis() (axis uint8, value int16) {
	return e[12], *(*int16)(unsafe.Pointer(&e[16]))
}

// Text is a text input event's UTF-8 text (SDL_TextInputEvent).
func (e *Event) Text() string {
	b := e[12:44]
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// Rect is SDL_Rect.
type Rect struct{ X, Y, W, H int32 }

// AudioSpec is SDL_AudioSpec.
type AudioSpec struct {
	Freq     int32
	Format   uint16
	Channels uint8
	Silence  uint8
	Samples  uint16
	_        uint16
	Size     uint32
	Callback uintptr
	Userdata uintptr
}

// The SDL functions used, bound by Load.
var (
	Init                           func(flags uint32) int32
	Quit                           func()
	GetError                       func() string
	SetHint                        func(name, value string) bool
	CreateWindow                   func(title string, x, y, w, h int32, flags uint32) uintptr
	DestroyWindow                  func(w uintptr)
	SetWindowTitle                 func(w uintptr, title string)
	ShowWindow                     func(w uintptr)
	SetWindowFullscreen            func(w uintptr, flags uint32) int32
	GetWindowFlags                 func(w uintptr) uint32
	GetDisplayUsableBounds         func(display int32, r *Rect) int32
	GetRendererOutputSize          func(r uintptr, w, h *int32) int32
	SetRenderTarget                func(r uintptr, t uintptr) int32
	SetRenderDrawColor             func(r uintptr, red, green, blue, alpha uint8) int32
	SetTextureScaleMode            func(t uintptr, mode int32) int32
	CreateRenderer                 func(w uintptr, index int32, flags uint32) uintptr
	DestroyRenderer                func(r uintptr)
	RenderClear                    func(r uintptr) int32
	RenderCopy                     func(r uintptr, t uintptr, src, dst unsafe.Pointer) int32
	RenderPresent                  func(r uintptr)
	CreateTexture                  func(r uintptr, format uint32, access, w, h int32) uintptr
	DestroyTexture                 func(t uintptr)
	UpdateTexture                  func(t uintptr, rect unsafe.Pointer, pixels unsafe.Pointer, pitch int32) int32
	PollEvent                      func(e *Event) int32
	SetRelativeMouseMode           func(enabled bool) int32
	ShowCursor                     func(toggle int32) int32
	CreateRGBSurfaceWithFormatFrom func(pixels unsafe.Pointer, w, h, depth, pitch int32, format uint32) uintptr
	SetWindowIcon                  func(w uintptr, surface uintptr)
	FreeSurface                    func(surface uintptr)
	CreateCursor                   func(data, mask *byte, w, h, hotX, hotY int32) uintptr
	SetCursor                      func(c uintptr)
	FreeCursor                     func(c uintptr)
	GetDefaultCursor               func() uintptr
	OpenAudioDevice                func(device unsafe.Pointer, iscapture int32, desired, obtained *AudioSpec, allowedChanges int32) uint32
	CloseAudioDevice               func(dev uint32)
	PauseAudioDevice               func(dev uint32, pause int32)
	QueueAudio                     func(dev uint32, data unsafe.Pointer, len uint32) int32
	GetQueuedAudioSize             func(dev uint32) uint32
	ClearQueuedAudio               func(dev uint32)

	// For doszer's window (internal/gui).
	RenderFillRect         func(r uintptr, rect *Rect) int32
	SetRenderDrawBlendMode func(r uintptr, mode int32) int32
	SetTextureBlendMode    func(t uintptr, mode int32) int32
	SetTextureColorMod     func(t uintptr, red, green, blue uint8) int32
	SetTextureAlphaMod     func(t uintptr, alpha uint8) int32
	RenderSetClipRect      func(r uintptr, rect *Rect) int32
	StartTextInput         func()
	GetWindowSize          func(w uintptr, width, height *int32)
	WaitEventTimeout       func(e *Event, timeout int32) int32
	GetDisplayDPI          func(display int32, ddpi, hdpi, vdpi *float32) int32
	GetWindowDisplayIndex  func(w uintptr) int32
	RaiseWindow            func(w uintptr)
	SetWindowMinimumSize   func(w uintptr, width, height int32)
	GetClipboardText       func() *byte
	SetClipboardText       func(text string) int32
	GetModState            func() int32

	InitSubSystem             func(flags uint32) int32
	NumJoysticks              func() int32
	IsGameController          func(index int32) int32
	GameControllerOpen        func(index int32) uintptr
	GameControllerClose       func(gc uintptr)
	GameControllerName        func(gc uintptr) string
	GameControllerGetButton   func(gc uintptr, button int32) uint8
	GameControllerGetAxis     func(gc uintptr, axis int32) int16
	GameControllerGetJoystick func(gc uintptr) uintptr
	JoystickInstanceID        func(j uintptr) int32
	Free                      func(p unsafe.Pointer)
	SetWindowSize             func(w uintptr, width, height int32)
	MinimizeWindow            func(w uintptr)
	MaximizeWindow            func(w uintptr)
	RestoreWindow             func(w uintptr)
	setWindowHitTest          func(w uintptr, cb uintptr, data uintptr) int32
	getVersion                func(v *[3]byte)
	getWindowWMInfo           func(w uintptr, info *[64]byte) int32
	RenderReadPixels          func(r uintptr, rect *Rect, format uint32, pixels unsafe.Pointer, pitch int32) int32
)

var loaded bool

// Load binds SDL2's functions from the library open returns a handle to.
func Load(handle uintptr, sym func(uintptr, string) (uintptr, error)) (err error) {
	if loaded {
		return nil
	}
	bind := func(fptr any, name string) {
		if err != nil {
			return
		}
		var p uintptr
		if p, err = sym(handle, name); err != nil {
			err = fmt.Errorf("SDL2: %s: %w", name, err)
			return
		}
		purego.RegisterFunc(fptr, p)
	}
	bind(&Init, "SDL_Init")
	bind(&Quit, "SDL_Quit")
	bind(&GetError, "SDL_GetError")
	bind(&SetHint, "SDL_SetHint")
	bind(&CreateWindow, "SDL_CreateWindow")
	bind(&DestroyWindow, "SDL_DestroyWindow")
	bind(&SetWindowTitle, "SDL_SetWindowTitle")
	bind(&ShowWindow, "SDL_ShowWindow")
	bind(&SetWindowFullscreen, "SDL_SetWindowFullscreen")
	bind(&GetWindowFlags, "SDL_GetWindowFlags")
	bind(&GetDisplayUsableBounds, "SDL_GetDisplayUsableBounds")
	bind(&GetRendererOutputSize, "SDL_GetRendererOutputSize")
	bind(&SetRenderTarget, "SDL_SetRenderTarget")
	bind(&SetRenderDrawColor, "SDL_SetRenderDrawColor")
	bind(&SetTextureScaleMode, "SDL_SetTextureScaleMode")
	bind(&CreateRenderer, "SDL_CreateRenderer")
	bind(&DestroyRenderer, "SDL_DestroyRenderer")
	bind(&RenderClear, "SDL_RenderClear")
	bind(&RenderCopy, "SDL_RenderCopy")
	bind(&RenderPresent, "SDL_RenderPresent")
	bind(&CreateTexture, "SDL_CreateTexture")
	bind(&DestroyTexture, "SDL_DestroyTexture")
	bind(&UpdateTexture, "SDL_UpdateTexture")
	bind(&PollEvent, "SDL_PollEvent")
	bind(&SetRelativeMouseMode, "SDL_SetRelativeMouseMode")
	bind(&ShowCursor, "SDL_ShowCursor")
	bind(&CreateRGBSurfaceWithFormatFrom, "SDL_CreateRGBSurfaceWithFormatFrom")
	bind(&SetWindowIcon, "SDL_SetWindowIcon")
	bind(&FreeSurface, "SDL_FreeSurface")
	bind(&CreateCursor, "SDL_CreateCursor")
	bind(&SetCursor, "SDL_SetCursor")
	bind(&FreeCursor, "SDL_FreeCursor")
	bind(&GetDefaultCursor, "SDL_GetDefaultCursor")
	bind(&OpenAudioDevice, "SDL_OpenAudioDevice")
	bind(&CloseAudioDevice, "SDL_CloseAudioDevice")
	bind(&PauseAudioDevice, "SDL_PauseAudioDevice")
	bind(&QueueAudio, "SDL_QueueAudio")
	bind(&GetQueuedAudioSize, "SDL_GetQueuedAudioSize")
	bind(&ClearQueuedAudio, "SDL_ClearQueuedAudio")
	bind(&RenderFillRect, "SDL_RenderFillRect")
	bind(&SetRenderDrawBlendMode, "SDL_SetRenderDrawBlendMode")
	bind(&SetTextureBlendMode, "SDL_SetTextureBlendMode")
	bind(&SetTextureColorMod, "SDL_SetTextureColorMod")
	bind(&SetTextureAlphaMod, "SDL_SetTextureAlphaMod")
	bind(&RenderSetClipRect, "SDL_RenderSetClipRect")
	bind(&StartTextInput, "SDL_StartTextInput")
	bind(&GetWindowSize, "SDL_GetWindowSize")
	bind(&WaitEventTimeout, "SDL_WaitEventTimeout")
	bind(&GetDisplayDPI, "SDL_GetDisplayDPI")
	bind(&GetWindowDisplayIndex, "SDL_GetWindowDisplayIndex")
	bind(&RaiseWindow, "SDL_RaiseWindow")
	bind(&SetWindowMinimumSize, "SDL_SetWindowMinimumSize")
	bind(&RenderReadPixels, "SDL_RenderReadPixels")
	bind(&GetClipboardText, "SDL_GetClipboardText")
	bind(&SetClipboardText, "SDL_SetClipboardText")
	bind(&GetModState, "SDL_GetModState")
	bind(&InitSubSystem, "SDL_InitSubSystem")
	bind(&NumJoysticks, "SDL_NumJoysticks")
	bind(&IsGameController, "SDL_IsGameController")
	bind(&GameControllerOpen, "SDL_GameControllerOpen")
	bind(&GameControllerClose, "SDL_GameControllerClose")
	bind(&GameControllerName, "SDL_GameControllerName")
	bind(&GameControllerGetButton, "SDL_GameControllerGetButton")
	bind(&GameControllerGetAxis, "SDL_GameControllerGetAxis")
	bind(&GameControllerGetJoystick, "SDL_GameControllerGetJoystick")
	bind(&JoystickInstanceID, "SDL_JoystickInstanceID")
	bind(&Free, "SDL_free")
	bind(&SetWindowSize, "SDL_SetWindowSize")
	bind(&MinimizeWindow, "SDL_MinimizeWindow")
	bind(&MaximizeWindow, "SDL_MaximizeWindow")
	bind(&RestoreWindow, "SDL_RestoreWindow")
	bind(&setWindowHitTest, "SDL_SetWindowHitTest")
	bind(&getVersion, "SDL_GetVersion")
	bind(&getWindowWMInfo, "SDL_GetWindowWMInfo")
	if err == nil {
		loaded = true
	}
	return err
}

// Error wraps SDL's last error message.
func Error(what string) error {
	msg := GetError()
	if msg == "" {
		return errors.New(what)
	}
	return fmt.Errorf("%s: %s", what, msg)
}

// Clipboard returns the clipboard's text, or "".
func Clipboard() string {
	p := GetClipboardText()
	if p == nil {
		return ""
	}
	defer Free(unsafe.Pointer(p))
	var b []byte
	for i := 0; i < 1<<20; i++ {
		c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}

// Hit test results (SDL_HitTestResult).
const (
	HitNormal = iota
	HitDraggable
	HitResizeTopLeft
	HitResizeTop
	HitResizeTopRight
	HitResizeRight
	HitResizeBottomRight
	HitResizeBottom
	HitResizeBottomLeft
	HitResizeLeft
)

// Point is SDL_Point.
type Point struct{ X, Y int32 }

// hitTest is the one window's hit test function; the callback made for
// it is made once (purego callbacks are never freed).
var (
	hitTest   func(x, y int32) int
	hitTestCB uintptr
)

// SetHitTest makes fn decide what each point of a borderless window is
// (window coordinates): a place that drags it, a resizing edge, or
// ordinary content (SDL_SetWindowHitTest).
func SetHitTest(w uintptr, fn func(x, y int32) int) error {
	hitTest = fn
	if hitTestCB == 0 {
		hitTestCB = purego.NewCallback(func(win uintptr, area *Point, data uintptr) uintptr {
			if hitTest == nil || area == nil {
				return HitNormal
			}
			return uintptr(hitTest(area.X, area.Y))
		})
	}
	if setWindowHitTest(w, hitTestCB, 0) != 0 {
		return Error("SDL_SetWindowHitTest")
	}
	return nil
}

// WindowHandle returns a window's native handle on Windows (its HWND), or
// 0 elsewhere or when SDL can't say (SDL_GetWindowWMInfo). The struct:
// SDL_version (3 bytes, set to the library's), SDL_SYSWM_TYPE (4 bytes,
// at 4), then the union, whose first member for Windows is the HWND (at
// 8).
func WindowHandle(w uintptr) uintptr {
	var info [64]byte
	var v [3]byte
	getVersion(&v)
	copy(info[:3], v[:])
	if getWindowWMInfo(w, &info) == 0 {
		return 0
	}
	const sysWMWindows = 1
	if *(*uint32)(unsafe.Pointer(&info[4])) != sysWMWindows {
		return 0
	}
	return *(*uintptr)(unsafe.Pointer(&info[8]))
}
