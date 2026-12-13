# libretro hosting facts

How doszer's built-in frontend hosts the core (`internal/libretro`).

What the built-in frontend (`internal/libretro`) must provide, verified
against DOSBox Pure 1.0 Preview 8 (`dosbox_pure_libretro.cpp`) and its
`libretro-common/include/libretro.h`.

| Topic | Behaviour | Source |
|---|---|---|
| VFS | Needed (version 3) only to list directories: OS image/shell discovery (`DBP_ScanSystem`) and case-insensitive path matching; also `remove`. Files are opened natively unless the path is a `scheme://` URI (`VFSIO::Use`) | `DBP_ScanSystem`, `VFSIO`, `fpath_nocase` |
| Core options | `DBP_Option::Get` falls back to the option's default when `GET_VARIABLE` returns no value, so a frontend only answers the options it sets | `retro_get_variable`, `DBP_Option::Get` |
| Keyboard | Key events through `SET_KEYBOARD_CALLBACK`'s callback (RETROK codes; repeats ignored by the core); `input_state(RETRO_DEVICE_KEYBOARD)` must report keys held | `CallBacks::keyboard_event`, `DBP_ReleaseKeyEvents` |
| Mouse | `input_state(RETRO_DEVICE_MOUSE)` X/Y as per-poll deltas, buttons through its input binds | `retro_run` |
| Time | Without `GET_PERF_INTERFACE` the core uses its own clock | `time_cb = dbp_cpu_features_get_time_usec` |
| Logging | Without `GET_LOG_INTERFACE` the core `vfprintf`s to stderr | `retro_fallback_log` |
| Notifications | The core reports problems ("Error in DOS.YML", "Corrupt gamepad mapping data") through `SET_MESSAGE_EXT`, falling back to its log only if the frontend refuses it; the built-in frontend prints warnings and errors to stderr ("DOSBox Pure: ..."), so a run's transcript keeps them | `dosbox_pure_libretro.cpp`, `emuthread_notify`, `retro_notify` |
| Pixel format | XRGB8888 (SDL's `RGB888`), software rendered | `retro_load_game`, `SET_PIXEL_FORMAT` |
| Disc swapping | `SET_DISK_CONTROL_EXT_INTERFACE` (else the plain one): images are every disc and floppy image in the content (`dbp_images`); a swap is `set_eject_state(true)`, `set_image_index`, `set_eject_state(false)`, called between `retro_run`s (it pauses the core's thread); `get_image_label` names the image file. Headless probe on a 3-disc archive under the OS image model: disc 2 mounted. Probe, 2026-12-04, on a 3-disc `.cue`/`.iso` archive: the core lists 4 images, the first disc's `.iso` again after the three `.cue`s, and mounts that one; the player folds an image into an earlier one of the same name minus extension | `retro_init`, `disk_control_callback`; probe, 2026-11-25 |
| Fast-forward | Read every `retro_run` through `GET_THROTTLE_STATE` (else `GET_FASTFORWARDING`). Fast-forward at rate 0 (unlimited, what the built-in frontend reports while Alt+F12 is held, as RetroArch does): up to 8 of 9 frames not rendered, cycles fixed at 10000 (real mode) or 30000 (protected), auto-adjust paused, MIDI delays skipped; the old cycles come back after. Without an answer the core never knows, and only the frontend's pacing changes | `retro_run`, `DBP_NeedFrameSkip`, `DBP_MidiDelay`; the frame-skip block before `DBP_SetRealModeCycles`'s callers |
| `FRONTEND.DBP` | Ignored by the core (standalone only), so the built-in frontend passes core options itself | `init_dosbox`, `#ifdef DBP_STANDALONE` |
| Gamepads | Ports 1-4 start in Gamepad Mapper mode (`dbp_port_mode`, set in `retro_init`), so the frontend need not call `retro_set_controller_port_device`. Each bind is read with `input_state(port, RETRO_DEVICE_JOYPAD, 0, id)` or, for sticks, `RETRO_DEVICE_ANALOG` index 0/1 id 0/1; analog-mapped buttons ask `RETRO_DEVICE_INDEX_ANALOG_BUTTON` first and fall back to the joypad when it's 0. The built-in frontend answers from SDL GameControllers, port N the Nth connected (internal/gamepad) | `retro_init`; `retro_run`; `dosbox_pure_pad.h`, `SetPortMode` |
| Analog range | Stick axes must stay within -0x7fff to 0x7fff (libretro.h): SDL's -32768 (fully up or left) wraps in `Bit16s dirval = val * dir` to -32768, below the 12000 key threshold, so a stick bound to keys released at full tilt; `internal/gamepad` clamps it | `DBP_InputBind::Update`; live, 2026-11-27 |
| Host cursor | Hidden while the mouse is captured (a transparent SDL cursor, `SDL_ShowCursor` as fallback), shown (the system arrow) while it isn't: released with Ctrl+F10, a hidden cursor left the user unable to see it over the window. Works on Windows; under WSLg the pointer stays visible (WSLg draws it through its RDP client, which ignored both), so test mouse feel with the Windows build | live tests, 2026-11-24/25 |

`internal/libretro`'s `TestProbe` runs real content headless and saves a
screenshot every few seconds (`DOSZER_PROBE_CONTENT`, `_SYSTEM`, `_OUT`,
`_FRAMES`, `_EVERY`; `_RAMDISK` for `bootos_ramdisk`, default `diff`;
`_PACED` to run in real time; `_SWAP` a frame after which to swap discs; `_KEYS` keys to press, `FRAME:KEY,...` with names such as `down*5`, `enter`, `text=c:\game`, which drives the start menu and an installer under `_PACED`; `_HOLD` frames a key stays down; `_MOUSE` `FRAME:DX,DY` moves and `FRAME:click` clicks, with Y halved by the pipeline): how to see what a game does in an OS image
session without a window, e.g. a startup script that leaves the screen
black. It logs the frame at which the core closed the session, if it did, and
writes `<out>/frames.txt`, a text line per screenshot (lit share, colour count, pixels changed since the last shot and their bounding box) plus a 64x16 brightness map, so a run can be judged without viewing images, and keeps the core's log in `<out>/core.log`, each line prefixed `+SECONDS fFRAME`. When the core starts a program (`[DOSBOX STATUS] Program:`), the transcript gets `# program NAME at frame N`; a second `PUREMENU` is `# core booted again at frame N`: the guest ended and the content restarted. A DOSBox abort (an `E_Exit`)
stops the run: DOSBox Pure reports it only as the log line `[DOSBOX] Crash:
<msg>` and the notification `DOS crashed: <msg>` (`DBP_Crash`,
`DBP_Shutdown` in `dosbox_pure_libretro.cpp`), then reboots the guest, so
`Run` returns an `*Abort` and the probe writes `<out>/crash.txt` (message,
frame, last 50 log lines) and fails. A window stays on the last screen
("Aborted") and restarts nothing. `DOSZER_PROBE_INPUT_RECORD=<file>` in a
window session records the mouse as `MS X Y B` lines (ms, guest pixels,
button mask 1 left, 2 right, 4 middle); keys have no place in that format.
Use a system directory of symlinks to the images, and `diff` or `true`,
so nothing is written to them. Saves are kept in `<out>/saves`: a startup
batch file can log to C:, read back through `vdisk.NewOverlay` over the
image and the `-CDRIVE.sav`, or to D:, whose `.sav` holds the written
sectors under any ramdisk setting (grep it for a marker).

A Windows 98 DOS window that has shown any output stays open, finished,
when its batch file ends, even hidden: `STARTRUN.VBS` waiting on
`WINDOWS.BAT` then never shuts Windows down. One `ECHO`, or a batch file
without `@ECHO OFF`, was enough (probe, 2026-11-25; silent batch files
closed the session, and Antara's closed it live). `prepare os` runs it as
`COMMAND.COM /C D:\WINDOWS.BAT >NUL`.

Windows 98 ships Windows Script Host 1.0 (`WSHOM.OCX` 5.0), with no
`SendKeys`/`AppActivate`; a startup script calling them fails behind the
hidden `WINDOWS.BAT` console and `START` waits on its unseen error box
forever. To get past a launcher, ship `PRESSKEY.EXE`
(`github.com/DemiCloud/presskey`) in the source and `START` it from
`WINDOWS.BAT` (`%` is `%%` there). Programs run under DOSBox Pure's
emulated CPU must not use CMOV/SSE (zig's default x86 CPU does).

A recorded window session writes `CORK.INP` (the mouse, `MS X Y B`) to its
run folder as it goes, with the pointer position in `input.log`. The kept
screens and save states are rewritten at each periodic state, and on an
abort `crash.txt`, the evidence and `session.json` ("failed") are written
at once, before the window is closed. A native crash in the core (no
`Crash:` line) still leaves only what was last written; registers at
`E_Exit` would need a patch to the core.

How a session ended is in `report.json` (`ended`) and as a `# ended:`
line in `transcript.log`: the window was closed, the core asked to shut
down, DOSBox aborted. On Windows a vectored exception handler (last in
line, after Go's own) turns a fatal native exception in the core into
`crash.txt` (code, address and module+offset, registers, the core log's
tail) and result `crashed`; no save state is taken then. A run whose
process vanished without finishing (`pid` in the report is gone) is
marked `died` by the next doszer start, with its last `ended` cause. The
guest's CPU state is not reachable without patching the core.

