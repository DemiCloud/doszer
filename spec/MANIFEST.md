# DOSZ Manifest Specification

| | |
|---|---|
| Format version | 1 |
| Status | Draft |
| Reference implementation | `doszer` |

## 1. Introduction

This specification defines `DOSZ.TOML`, a manifest describing how to build a
`.dosz` archive for [DOSBox Pure](https://github.com/libretro/dosbox-pure)
that runs without per-game frontend configuration.

A manifest serves two purposes:

- **Build description**: it records how an archive was built from a source
  directory, so the archive can be rebuilt consistently.
- **Recipe**: combined with media the user supplies, it reproduces an archive
  without distributing the archive's content.

This specification defines the manifest format, the processing model, the
archive an implementation produces, and how equivalence between archives is
determined. It does not define any command-line interface or configuration
file of an implementation.

## 2. Conventions

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD",
"SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this
document are to be interpreted as described in BCP 14 (RFC 2119, RFC 8174)
when, and only when, they appear in all capitals.

Paths in the manifest use `/` as separator and are relative unless stated
otherwise. A path has no empty component (no leading, trailing or doubled
`/`), no `.` or `..` component, and no `\`. Path matching is
case-insensitive, because the guest file systems are.

## 3. Terminology

| Term | Meaning |
|---|---|
| Archive | A ZIP file with the `.dosz` extension, loaded by DOSBox Pure as content. |
| Source | A directory containing a manifest and the files an archive is built from. |
| Media | A disc image identified in the manifest (§7). |
| System directory | The frontend's BIOS/system directory as seen by DOSBox Pure. |
| OS image | A bootable hard disk image (`.vhd`, `.img`) with an installed operating system. |
| System shell | An archive containing an operating system that runs on DOSBox's built-in DOS. |
| Parent | An archive layered beneath another archive. |
| Runtime | A system shell or OS image, with what it provides (§13). |
| Implementation | Software that processes manifests according to this specification. |

## 4. Boot models

An archive uses exactly one boot model.

| Model | OS location | C: drive | Archive contents appear on | Typical use |
|---|---|---|---|---|
| Plain | None (built-in DOS) | The archive | C: | DOS programs |
| Shell | System directory, `.dosz` | Shell, layered under the archive | C: (merged with the shell) | Programs for an environment that runs on DOS, e.g. Windows 3.x |
| OS image | System directory, `.vhd`/`.img` | The OS image | D: (separate drive) | Programs for an operating system that boots itself, e.g. Windows 95 or 98, or a DOS other than the built-in one |

Under the OS image model, CD-ROM images in the archive appear as E:.

> A shell is files run by DOSBox Pure's built-in DOS, so it can hold any
> environment started from DOS. Windows 95 and 98 cannot be shells: they
> start from their own DOS, which has to boot from a disk.

A shell is merged with the archive file by file; archive files replace shell
files of the same name. An OS image is read by the guest OS directly; archive
files cannot replace anything on it.

## 5. Manifest

### 5.1 Encoding and location

A manifest MUST be a [TOML 1.0](https://toml.io/en/v1.0.0) document encoded as
UTF-8, named `DOSZ.TOML`, at the root of the source. An implementation MUST
ignore a leading UTF-8 byte order mark (`EF BB BF`), which some editors
write.

### 5.2 Top-level keys

| Key | Type | Required | Meaning |
|---|---|---|---|
| `format` | integer | yes | Specification version. MUST be `1`. |
| `name` | string | no | Canonical name. If absent, the source directory name is used. |
| `notes` | string | no | Free-form text. |

### 5.3 `[boot]`

| Key | Type | Meaning |
|---|---|---|
| `exec` | string | Plain model: DOS path of the program or batch file to run, e.g. `C:\GAME\GAME.EXE`. MAY include arguments after a space. |
| `shell` | string | Shell model: system shell path relative to the system directory, without extension. |
| `os` | string | OS image model: OS image path relative to the system directory, without extension. |
| `parent` | string | File name, with extension, of an archive layered beneath this one. Resolved in the archive's directory. |
| `disc` | string | Label of the disc image to mount at startup. |
| `skip` | integer | Number of frames to skip at startup. |
| `input` | string | Keys to type from startup, e.g. to get past a game's launcher or setup screen. Written to `DOS.YML` (§6.8.3). |

At most one of `exec`, `shell` and `os` MUST be set. `parent` MAY be combined
with any of them; an installation (§5.14) of an archive with a `parent` runs over it. `skip` requires one of `exec`, `shell` or `os`; DOSBox Pure
ignores it otherwise. `disc` MAY be used alone. `input` requires one of
`exec`, `shell` or `os`, and MUST NOT be combined with `skip`, which DOSBox
Pure applies in its place.

`input` is a sequence of keys, typed one after another in order: a
character, typed as on a US keyboard - a letter (upper case with Shift),
a digit, or one of ``-=[];'`\,./!@#$%^&*)_+{}:"~|<>?`` (`((` types `(`) -
or a command in parentheses:

| Command | Meaning |
|---|---|
| `(KEY)` | Press and release a key, named as a §5.9 keyboard action, e.g. `(enter)`, `(space)`, `(f4)` |
| `(KEY:down)`, `(KEY:up)` | Hold or release a key, for combinations, e.g. `(leftalt:down)(f4)(leftalt:up)` |
| `(wait:N)` | Wait N milliseconds of emulated time |
| `(waitmodechange)` | Wait until the video mode changes, at most 30 seconds |
| `(delay:N)` | Wait N milliseconds between the keys that follow (70 until set) |

Command names are matched case-insensitively. A space is typed as
`(space)`: `input` contains no space characters.

> While keys are typed, DOSBox Pure draws nothing, drops the sound and
> runs as fast as it can, so a launcher passed this way takes moments.
> Times count emulated time. Typing stops early if the program started
> ends.

`skip` depends on emulation timing. A manifest that sets `skip` SHOULD record
the frontend options it was measured with in `notes`.

An archive that only holds files other archives share (a shell, a common
library), and is not meant to be played on its own, SHOULD be named with
the extension `.dosp`, so that a frontend listing `.dosz` files does not
offer it as a game. DOSBox Pure resolves a parent by its full file name,
whatever the extension.
Such an archive SHOULD NOT contain `WINDOWS.BAT`: DOSBox Pure runs the
first of `WINDOWS.BAT`, `AUTOEXEC.BAT` and `WINDOWS\WIN.COM` it finds in
the content when a shell starts, so a parent's would start its program
in every child without one of its own.

### 5.4 `[layout]`

| Key | Type | Meaning |
|---|---|---|
| `trim` | array of strings | Glob patterns of files to remove. `**` matches any number of directories. |
| `flatten` | boolean | Collapse directories that contain only a single subdirectory (§6.3). Default `false`. |

`[[layout.rewrite]]`, zero or more:

| Key | Type | Meaning |
|---|---|---|
| `from` | string | Literal text to replace. Matched case-insensitively. |
| `to` | string | Replacement text. |
| `files` | array of strings | Glob patterns of files to apply the rewrite to. |

### 5.5 `[pack]`

| Key | Type | Meaning |
|---|---|---|
| `store` | array of strings | File extensions, without a leading dot, stored uncompressed. |
| `audio` | string | Encoding of CD audio tracks: `"ogg"` (default) or `"wav"`. |

### 5.6 `[[source.media]]`

Zero or more entries identifying disc images.

| Key | Type | Required | Meaning |
|---|---|---|---|
| `id` | string | yes | Identifier referenced by `[[extract]]`. Unique within the manifest. |
| `label` | string | no | Human-readable name, e.g. the original file name. |
| `redump` | string | no | Reference to the disc's [Redump](https://redump.info) entry, e.g. its disc page URL (`https://redump.info/disc/<id>/`). Informational only; Redump hashes are not normalized track hashes (§7.2). |
| `redump_name` | string | no | The disc's name in Redump's datfile, recorded when the dump's tracks matched that entry. Informational. |
| `tracks` | array of tables | yes | One entry per track, in track order. |

Each `tracks` entry:

| Key | Type | Required | Meaning |
|---|---|---|---|
| `type` | string | yes | `"data"` or `"audio"`. |
| `sha1` | string | yes | Normalized track hash (§7.2), 40 lowercase hexadecimal characters. |
| `redump_sha1` | string | no | The track's SHA-1 as Redump records it (the dumped track file: raw sectors, pregap included), 40 lowercase hexadecimal characters. |

A converted disc image (§6.4) keeps a data track's user data and an audio
track's samples from INDEX 01. Redump's hash can be reproduced from it for
a Mode 1 data track, whose other sector bytes (sync, header, EDC and ECC,
ECMA-130 §14) follow from the sector's address and user data; for a Mode 2
Form 1 (CD-ROM XA) data track whose subheaders follow its ISO 9660 file
system, as mastering tools write them (end of record on each volume
descriptor; end of record and of file on the descriptor set terminator and
on the last sector of every file, directory and path table; data on the
other sectors of those; zero on sectors none of them uses); and for an
audio track kept as WAV whose pregap was digital silence. The conversion
does not record whether a data track was Mode 1 or Mode 2, so both may be
tried. An implementation MAY check `redump_sha1` by rebuilding the track's
raw sectors so. A track that does not reproduce its value MUST NOT make
the archive invalid, and SHOULD produce a warning: a pregap that was not
silent, or subheaders a disc's mastering set otherwise, cannot be
reproduced, and an Ogg Vorbis track cannot be checked at all.

> Recorded beside the normalized hashes (`sha1`), `redump_name` and
> `redump_sha1` say which Redump dump the archive's disc came from; the
> normalized hashes are what §7.3 verifies.

### 5.7 `[[extract]]`

Copies content from identified media into the build.

| Key | Type | Meaning |
|---|---|---|
| `media` | string | `id` of a `[[source.media]]` entry. |
| `from` | string | Path within the media's data track file system, or `/` for its root directory. A directory copies its contents recursively. |
| `to` | string | Destination path within the build. |

In the data track's ISO 9660 file system, a file's name is its file
identifier without the version number (`;1`) and, when its extension is
empty, without the separator `.`: `README.;1` is the file `README`. A record
whose Associated File flag is set (ECMA-119 §9.1.6, bit 2; the resource fork
of a Macintosh hybrid disc) is not a file of that file system and is ignored.

If `[[extract]]` is absent, media files present in the source are included
whole (§6.4).

### 5.8 `[[file]]`

Files whose content is given in the manifest.

| Key | Type | Meaning |
|---|---|---|
| `path` | string | Destination path within the build. |
| `text` | string | File content. Line endings are normalized per §6.6. |

### 5.9 `[[input.pad]]`

Gamepad mappings, zero to eight entries. The first entry maps controller
port 1, the second port 2, and so on. An entry with no keys leaves its port
unmapped.

Each key names a gamepad control and is OPTIONAL. Controls use the libretro
RetroPad layout, in which `b`, `a`, `y` and `x` are the bottom, right, left
and top face buttons:

| Key | Control |
|---|---|
| `b`, `a`, `y`, `x` | Face buttons |
| `up`, `down`, `left`, `right` | D-pad |
| `select`, `start` | Select and Start |
| `l`, `r`, `l2`, `r2` | Shoulder buttons and triggers |
| `l3`, `r3` | Stick buttons |
| `lstick_left`, `lstick_right`, `lstick_up`, `lstick_down` | Left analog stick directions |
| `rstick_left`, `rstick_right`, `rstick_up`, `rstick_down` | Right analog stick directions |
| `wheel` | Array of strings: the action wheel's items, at most 100 |

Every value other than `wheel`, and every `wheel` item, is a binding string:
one to four action names joined by `+`, optionally followed by a space and a
label, e.g. `"space Fire"` or `"leftctrl+x Use Item"`. Pressing the control
performs every action at once. A label MUST NOT contain a control character
or the sequence ` #`, and leading and trailing spaces are not part of it.

Action names are matched case-insensitively:

| Action | Names |
|---|---|
| Keyboard key | `1`-`0`, `a`-`z`, `f1`-`f12`, `esc`, `tab`, `backspace`, `enter`, `space`, `leftalt`, `rightalt`, `leftctrl`, `rightctrl`, `leftshift`, `rightshift`, `capslock`, `scrolllock`, `numlock`, `grave`, `minus`, `equals`, `backslash`, `leftbracket`, `rightbracket`, `semicolon`, `quote`, `period`, `comma`, `slash`, `extra_lt_gt`, `printscreen`, `pause`, `insert`, `home`, `pageup`, `delete`, `end`, `pagedown`, `left`, `up`, `down`, `right`, `kp1`-`kp9`, `kp0`, `kpdivide`, `kpmultiply`, `kpminus`, `kpplus`, `kpenter`, `kpperiod` |
| Mouse | `mouse_move_up`, `mouse_move_down`, `mouse_move_left`, `mouse_move_right`, `mouse_left_click`, `mouse_right_click`, `mouse_middle_click`, `mouse_speed_up`, `mouse_speed_down` |
| Joystick | `joy_up`, `joy_down`, `joy_left`, `joy_right`, `joy_button1`-`joy_button4`, `joy_hat_up`, `joy_hat_down`, `joy_hat_left`, `joy_hat_right`, `joy_2_up`, `joy_2_down`, `joy_2_left`, `joy_2_right` |
| Frontend | `menu` (DOSBox Pure's menu and on-screen keyboard), `wheel` (opens the action wheel), `hold_port1`-`hold_port4` (the controller acts as that port's mapping while held) |

A stick direction bound to a mouse or joystick movement moves it in
proportion to the stick, e.g. `lstick_left = "joy_left"` with
`lstick_right = "joy_right"`.

### 5.10 Extensions

Keys beginning with `x-` are reserved for implementation-specific extensions.
Implementations MUST ignore `x-` keys they do not recognize. Any other
unrecognized key MUST be treated as an error.

### 5.11 `[icon]`

The archive's icon, for a frontend to show (§12).

| Key | Type | Meaning |
|---|---|---|
| `path` | string | Required. An ICO file, a PNG, GIF, JPEG or BMP image, or a program (an MZ executable with an NE or PE header) that has an icon resource. A path within the build, or, with `media`, within that media's data track file system as `[[extract]]` `from` takes it (§5.7). |
| `media` | string | `id` of a `[[source.media]]` entry to read `path` from. |
| `index` | integer | Which of a program's icons: its icon groups in resource table order (§6.8.4), counted from `0`. Default `0`. Ignored for an ICO file or an image. |

`[icon]` reads its file without adding it to the build: an icon read from
media needs no `[[extract]]`, and a file in the build stays as it is.

> A disc's icon is often named by the `icon=` line of its `AUTORUN.INF`,
> as an ICO file or a program and icon index.

### 5.12 `[machine]`

The emulated machine, for a game that needs settings other than the
frontend's defaults: a CPU speed, more or less memory, a video or sound
card. Written to `DOS.YML` (§6.8.3), which DOSBox Pure applies at
startup. Every key is OPTIONAL; a key not set leaves that setting to the
frontend. Keys are written as `DOS.YML` names them.

| Key | Type | Meaning |
|---|---|---|
| `cpu_type` | string | `auto`, `generic_386`, `generic_486`, `generic_pentium` or `generic_pentium_mmx` |
| `cpu_cycles` | integer | Emulated speed in cycles (instructions per millisecond), at least 100 |
| `cpu_hz` | integer | Emulated speed as a CPU clock in kHz, at least 500 |
| `cpu_year` | integer | Emulated speed of a typical PC of that year, at least 1970 |
| `cpu_max_cycles`, `cpu_max_hz`, `cpu_max_year` | integer | As `cpu_cycles`, `cpu_hz` and `cpu_year`, as the most the speed may reach, adjusting below it |
| `mem_size` | integer | Memory in KB, a positive multiple of 1024 |
| `mem_xms`, `mem_ems`, `mem_umb` | boolean | Extended (XMS), expanded (EMS) and upper (UMB) memory |
| `mem_doslimit` | integer | Conventional memory DOS reports, in KB, at least 1 |
| `video_card` | string | `generic_svga`, `generic_hercules`, `generic_cga`, `generic_ega`, `generic_vga`, `generic_tandy`, `generic_pcjr`, `tandy`, `pcjr`, `svga_s3_trio`, `svga_tseng_et3000`, `svga_tseng_et4000` or `svga_paradise_pvga1a` |
| `video_memory` | integer | Video memory in KB, a positive multiple of 1024 |
| `video_voodoo` | string | `v1_8mb`, `v1_4mb` or `none`: a 3dfx Voodoo card |
| `video_cga_composite` | boolean | CGA composite colour |
| `sound_card` | string | `sb16`, `sb1`, `sb2`, `sbpro1`, `sbpro2`, `gameblaster` or `none` |
| `sound_port` | string | The sound card's I/O port in hexadecimal, e.g. `"220"` |
| `sound_irq`, `sound_dma`, `sound_hdma` | integer | The sound card's IRQ, DMA and high DMA channels, at least 0 |
| `sound_midi`, `sound_mt32`, `sound_sc55` | boolean or string | A General MIDI, MT-32 or SC-55 device: `true` or `false`, or the name of the soundfont or ROM set to use as the frontend lists it |
| `sound_gus` | boolean | A Gravis UltraSound |
| `sound_tandy` | boolean | Tandy sound |
| `volume_sb`, `volume_midi`, `volume_adlib`, `volume_speaker`, `volume_cdrom`, `volume_other` | integer | A source's volume in percent, at least 0; `100` leaves it unchanged |

At most one of `cpu_cycles`, `cpu_hz`, `cpu_year`, `cpu_max_cycles`,
`cpu_max_hz` and `cpu_max_year` MAY be set. A string MUST NOT contain a
control character or the sequence ` #`, and MUST NOT begin or end with a
space.

> A frontend that changes a setting needing a restart restarts the
> machine once, at startup.

### 5.13 `[ids]`

The game's identifiers in outside databases, for a frontend to link to or
look the game up by. Every key is OPTIONAL.

| Key | Type | Meaning |
|---|---|---|
| `wikidata` | string | Wikidata item, `Q` and digits, e.g. `"Q389138"` |
| `mobygames` | integer | MobyGames game ID, the number in its game page's address, at least 1 |
| `pcgamingwiki` | string | PCGamingWiki page name, e.g. `"Betrayal_in_Antara"` |
| `igdb` | string | IGDB game slug: lower-case letters, digits and `-`, e.g. `"betrayal-in-antara"` |

A string MUST NOT contain a space or a control character.

> Wikidata records the others for many games (MobyGames game ID P11688,
> PCGamingWiki ID P6337, IGDB game ID P5794).

### 5.14 `[install]`

How to run the game's installer without anyone at the keyboard, so that
anyone holding the media can reproduce the same files. The table is
OPTIONAL and has no effect on the archive's contents or runtime files
(§6.8).

| Key | Type | Meaning |
|---|---|---|
| `input` | string | Keys to type and the mouse to move and click from startup, with the grammar and commands of §5.3 and the mouse commands below, to answer the installer's questions. |
| `end_on_input` | boolean | `false` when absent. When `true`, the installation ends when `input` has been typed to its end, whether or not the installer has ended. Needs an `input` with a mouse command. |
| `dir` | array of strings | The folders of the guest's drive, written with `/` (like `Program Files/Game`), whose files are the result: hashed by `expect` and extracted. Absent: the implementation picks the one folder the installer changed most. The first holds the generated registry file. A game with several installers, such as an expansion that installs apart from its base game, lists each one's folder. |
| `timeout` | integer | Seconds of real time the installation MAY take: 1 to 3600, 600 when absent. |
| `media` | array of strings | `id`s of `[[source.media]]` (§5.6) the installer needs, in the order the guest sees them (the first as the first disc or disk drive's medium). |
| `expect` | string | SHA-256 of the installation's result (below), 64 lower-case hexadecimal digits. |
| `step` | array of tables | REQUIRED, at least one. The installers, run in order in the one session (below). |

**Running.** An implementation that runs an installation from this table
MUST start the guest with the first step's `exec` as its startup program, with every medium
of `media` available to it, type `input` as `[boot]` `input` does (§5.3),
and end the session when the last step has ended (under the shell
and OS image models, as §12's start script does: the program is run from
it, and the guest then shuts down). It then takes the changes the session
made to the guest's drives as the installation's result. If the session
has not ended `timeout` seconds after it started, the implementation MUST
end it, MUST NOT use any change it made, and MUST report the failure.

An implementation MUST NOT ask anything of whoever runs it during the
installation. A medium in `media` that is not found, or whose files do not
match its `[[source.media]]` identification (§7), is an error and the
installation MUST NOT start.

**`end_on_input`.** Some installers do their work and then stay open, on a window or a message no key answers, or end only when a person closes them. When `end_on_input` is `true`, an implementation MUST end the session as soon as `input` has been typed to its end, including its last `(wait:N)`, take the guest's drives as they are then, and MUST NOT treat the unended installer as a failure. If the last step ends before that, the session ends as above and `input` is not typed further. The installer's files are only complete if `input` waits long enough for it to finish its work, as it does for any installer; `timeout` still applies. It needs `input` to use a mouse command, as only then does the implementation type `input` itself and know when it is done.

**`[[install.step]]`.** Each table is one installer; a game's expansion often has its own, on its own disc. A step has:

| Key | Type | Meaning |
|---|---|---|
| `exec` | string | REQUIRED. DOS path of the installer program, as the guest sees it while the installer runs (§4), e.g. `D:\INSTALL.EXE`. MAY include arguments after a space. |
| `wait_for` | string | File name, with no path, of a program the installer starts and then leaves running after `exec` has ended, e.g. `ISSET32.EXE`. Only under the OS image model (§4). |
| `ready` | string | DOS path, with no space, of a file that exists only once this step's disc is in the drive. Not for the first step. The program `exec` names when absent. |

An implementation MUST start each step only after the one before it has ended, as `exec` and `wait_for` define ending, in the same session and guest, and MUST end the session when the last one has ended. `media` lists every medium of every step; they share the first disc drive, and `input` swaps them with `(disc:N)`. An implementation MUST hold each step after the first until its `ready` file (the program its `exec` names when absent) exists, so that `input` has time to put its disc in. `input`, `end_on_input`, `timeout` and `expect` apply to the session as a whole: `input` is typed once, from startup, across all steps, and `expect` hashes the result of all of them. These steps are not §13.5's, which belong to a runtime manifest and have a `do` kind.

**`wait_for`.** Some installers are a stub that starts the real installer as a separate process and ends at once, so the program `exec` started ends long before the installation does. When `wait_for` is set, an implementation MUST NOT end the session when `exec` ends, but when the first process whose file name is `wait_for` (compared ignoring case, in any folder) has started and then ended. If no such process has started 60 seconds after `exec` ended, it MUST treat `exec` alone as the installer and end the session. `timeout` counts from the start of the session in both cases.

**Expansions.** Where an expansion's files go follows the programs a person launches, since a front end launches one program per game file and cannot offer a choice inside an archive:

| The expansion | Archive |
|---|---|
| Adds content to the base game and has no program of its own | One archive: the base game's and the expansion's installers are steps of one `[install]` (its `dir` lists each folder). |
| Has its own program, which also plays the base game | One archive, launching the expansion's program; installed as above. |
| Has its own program, and the base game is still a separate game | Two archives: the expansion's has `[boot]` `parent` (§5.3) set to the base game's. |

**Parent.** When `[boot]` `parent` is set, an implementation MUST run the installation over the parent's archive and its own parents (§6.8), as a player does, and MUST import the registry files the parent chain holds (`INSTALL.REG`, in any folder) before the first step, so that an installer looking for the base game finds it. The installer MUST install the expansion to the operating system's drive; the result, and so `expect`, is the files it adds there, never the parent's. An expansion whose installer changes the base game's own files belongs in one archive with it (the first two rows above). The parent's archive MUST exist before the installation; an implementation MUST report it missing rather than build it.

A child's `[boot]` `disc` (line 3 of `AUTOBOOT.DBP`) names an image DOSBox Pure itself loaded as content, never a file in the parent's archive. A child that needs the parent's disc (an expansion that checks for the base game's CD) MUST either carry its own copy or mount the parent's image with `IMGMOUNT` from its `WINDOWS.BAT`, since the parent's files appear in the child's C: (`drive_zip.cpp`, `MountWithDependencies`). The second is untested.

`input` is typed once, from startup; waiting for the installer is written
in it with `(wait:N)` and `(waitmodechange)`.

Besides §5.3's, `install.input` MAY use mouse commands, for an installer
that only a mouse answers:

| Command | Meaning |
|---|---|
| `(mouse:X,Y)` | Move the pointer to column X, row Y of the guest's screen, in its pixels from the top left corner (0,0) |
| `(click)`, `(click:right)`, `(click:middle)` | Press and release that mouse button (the left when unnamed) |
| `(doubleclick)` | Click the left button twice, quickly |
| `(disc:N)` | Put the Nth medium of `media` (counting from 1) in the first disc drive, as a person swaps discs. `N` MUST NOT exceed the length of `media`. A guest OS may report the drive not ready when it first reads the new disc, and wait for a key; `input` then answers it (`r`, retry) after a `(wait:N)` long enough for the guest to notice the disc. |

An implementation without a mouse for the guest MUST refuse an `input` that
uses these commands. `[boot]` `input` MUST NOT use them: DOSBox Pure's
`run_input` has no mouse command. It cannot react to what the
installer shows, and it has no command that changes the medium in a drive:
the media of one installation are the discs of one drive, swapped by
`(disc:N)`.

**Result and `expect`.** The result is the set of files the session added
or modified that are collected into the game's files (§6.1), each with its
path in upper case, `/` as separator, and its content. Its
hash is the SHA-256 of the text made of one line per file, in the order of
the paths compared bytewise, of the form
`<path> <SHA-256 of the content as 64 lower-case hexadecimal digits>` and a
line feed. File dates, times, attributes and sizes are not part of it,
and an implementation MUST give the files that reach an archive the dates
§8 requires, not the emulated clock's. Files the installer writes that
depend on when or how the installation ran (logs, temporary files,
registry or configuration files holding a date or a name) are not
normalised by the implementation: the manifest MUST remove them with
`[layout]` `trim` (§5.4), which the hash is taken after. A value the user
would supply (a name, a serial number) MUST be a fixed value in `input`:
the result then does not depend on who runs the installation.

When `expect` is set, an implementation MUST compare the result's hash to
it before using the result, and on a mismatch MUST NOT use any of it, MUST
remove anything it wrote, and MUST report both hashes. Without `expect`
it SHOULD report the hash, for the author to record.

> The hash covers the captured files, not the archive: an archive's bytes
> depend on the whole build (compression, `[pack]`, the other files), and a
> change there would otherwise read as an installer that no longer
> reproduces. The same archive is then reproduced by §9 from that file set.
>
> An implementation SHOULD run the installation with a fixed emulated clock
> and no host-dependent input, so that two runs give the same files; a
> guest that reads the time still gets files whose content may differ, and
> `expect` is what detects that.
>
> A manifest for an unattended installation needs the installer's
> keystrokes, found by trying: the same `input` is not portable to a
> different version of the installer.

## 6. Processing model

An implementation MUST produce output equivalent (§9) to performing the
following steps in order. Paths in each step refer to the build as left by the
previous step.

### 6.1 Collect

The build starts with the source directory's files, excluding `DOSZ.TOML`,
followed by the result of every `[[extract]]` entry in manifest order, then
every `[[file]]` entry. A later entry replaces an earlier file at the same path.

### 6.2 Trim

Every file matching a `trim` pattern is removed. Directories left empty are
removed.

### 6.3 Flatten

If `flatten` is `true`: any directory whose only entry is a single
subdirectory is replaced by that subdirectory, repeatedly, until no such
directory remains. The build root is never removed, and no file is moved to
the build root by flattening. A build in which replacing a directory would
give it the same name as another entry in its directory, compared
case-insensitively (§2), is rejected (§11).

### 6.4 Media

A disc image is a CUE sheet in the build together with the files it
references, resolved relative to the CUE sheet. Every disc image whose
referenced files are all present in the build is converted track by track:

| Input track | Output file | CUE `FILE` type | CUE `TRACK` mode |
|---|---|---|---|
| Data track | The track's 2048-byte user data (§7.2) from INDEX 01, in order: an ISO 9660 image | `BINARY` | `MODE1/2048` |
| Audio track in a `BINARY` file | The track's samples from INDEX 01 to the end of the track, encoded per `[pack].audio` as Ogg Vorbis or 16-bit PCM WAV, 44.1 kHz, 2 channels | `OGG` or `WAVE` | `AUDIO` |
| Audio track in any other file | The file, unchanged | unchanged | `AUDIO` |

A converted track's pregap (its INDEX 00 to INDEX 01 span plus any `PREGAP`)
is not included in its output file. The converted CUE sheet instead gives
it as a `PREGAP` command, with the track's `INDEX 01` at `00:00:00`, so
every track keeps its position on the disc. An unchanged file keeps its
tracks' `PREGAP` and `INDEX` commands as they were.

A CUE sheet referencing the output files replaces the original in the same
directory. If its tracks match a `[[source.media]]` entry, it is named
`<name>.cue` (`<name> (<id>).cue` if the manifest has more than one
`[[source.media]]` entry), where `<name>` is the manifest's effective name
(§8.3) and `<id>` is the entry's `id`. Otherwise it keeps its name. With
`<base>` the CUE sheet's name without its extension, output files are named:

| Output file | Name |
|---|---|
| First data track | `<base>.iso` |
| Any other track | `<base> (Track NN).<ext>`, where `NN` is the two-digit track number and `<ext>` is `iso`, `ogg`, `wav`, or an unchanged file's own extension |

An unchanged file referenced by more than one track keeps its name. Files
the original CUE sheet referenced are removed from the build.

> DOSBox Pure lists every ISO and CUE file in the content as a separate disc
> image, except one sharing a CUE sheet's name without its extension; naming
> the data track `<base>.iso` keeps it from being listed twice.

### 6.5 Rewrite

Each `[[layout.rewrite]]` rule, in manifest order, replaces every
case-insensitive occurrence of `from` with `to` in each file matching its
`files` patterns that contains no NUL byte. A matching file need not have a
text file name (§6.6): a rule's patterns name its files explicitly, e.g. a
game's INI-format `RESOURCE.CFG`. Rewrites MUST NOT be applied to a file
containing a NUL byte.

### 6.6 Text normalization

A file is a text file if its name matches `*.BAT`, `*.INI`, `*.CONF` or
`CONFIG.SYS` and it contains no NUL byte. Text files MUST use CRLF line
endings and end with a line ending.

### 6.7 Exclusion

Files matching `desktop.ini`, `Thumbs.db`, `ehthumbs.db`, `.DS_Store`, `._*`
or `*:Zone.Identifier` MUST NOT be included.

### 6.8 Runtime files

The following files are generated at the archive root:

| File | Condition | Content |
|---|---|---|
| `AUTOBOOT.DBP` | Any of `exec`, `shell`, `os`, `disc`, `skip` set | §6.8.1 |
| `<parent>.parent` | `parent` set | Empty |
| `PADMAP.DBP` | `[[input.pad]]` present | §6.8.2 |
| `DOS.YML` | `input` set, `[machine]` has a key set, or the first `[[input.pad]]` entry has a binding §6.8.3 can express | §6.8.3 |
| `DOSZ.ICO` | `[icon]` present | §6.8.4 |
| `DOSZ.TOML` | Always | The manifest (§8.3) |

A generated file replaces any file of the same name in the build, except
`DOS.YML` (§6.8.3). No other empty file at the archive root whose name ends
in `.parent` (compared case-insensitively) MAY be included.

> DOSBox Pure reads every empty root `.parent` file as a parent marker, and
> refuses to open an archive that has more than one. A marker left over from
> an earlier `parent` would name a parent the manifest does not.

> DOSBox Pure applies `PADMAP.DBP` as the controller mapping, ahead of any
> other. The mapping in `DOS.YML` supplies the labels shown for bindings
> with the same actions, and becomes port 1's mapping if the player resets
> theirs. A player's own changes are saved over both.

#### 6.8.1 `AUTOBOOT.DBP`

Lines separated by CRLF, with no trailing line ending:

| Line | Content |
|---|---|
| 1 | `exec` value, `S*<shell>`, `O*<os>`, or empty |
| 2 | `skip` value, or empty |
| 3 | `disc` value, or empty |

Trailing empty lines MUST be omitted.

#### 6.8.2 `PADMAP.DBP`

A byte `0`, then one block per `[[input.pad]]` entry, in order. A block is
a byte giving its number of bindings, then the bindings: each bound control
in control ID order, then each `wheel` item in order.

| Control | ID |
|---|---|
| `b`, `y`, `select`, `start`, `up`, `down`, `left`, `right`, `a`, `x`, `l`, `r`, `l2`, `r2`, `l3`, `r3` | 0-15, in that order |
| `lstick_left` and `lstick_right` | 16 |
| `lstick_up` and `lstick_down` | 17 |
| `rstick_left` and `rstick_right` | 18 |
| `rstick_up` and `rstick_down` | 19 |
| A `wheel` item | 20 |

A binding is a byte `ID + 64 × (n − 1)`, where `n` is its number of
actions, followed by its actions. For IDs 0-15 and 20, each action is one
byte, its code. For IDs 16-19, which combine two opposite directions, `n`
is the larger of the two directions' action counts, and each action is two
bytes: the code of the left or up direction's action at that position,
then the right or down direction's, or `0` where a direction has fewer.

| Action | Code |
|---|---|
| Keyboard keys, in the order listed in §5.9 | 1-102 |
| Mouse, then joystick actions, in the order listed in §5.9 | 200-224 |
| `menu` | 225 |
| `wheel` | 226 |
| `hold_port1`-`hold_port4` | 227-230 |

#### 6.8.3 `DOS.YML`

A line `run_input: ` followed by `[boot]` `input`, if set. Then one line
per `[machine]` key set, in the order of §5.12's table (a row
naming several keys in the order it names them): the key, `: `, and its
value - an integer in decimal, a boolean as `true` or `false`, a string
as it is. Then one line per binding of the first `[[input.pad]]` entry whose actions are
all keyboard, mouse, joystick or `wheel` actions, in the order of §6.8.2's
control IDs (`lstick_left` before `lstick_right`, `lstick_up` before
`lstick_down`), then one line per such `wheel` item. A line is
`input_pad_<control>: ` or, for the `n`th wheel item line counting from 1,
`input_wheel_<n>: `, followed by the binding string with its action names
in lowercase, joined by `+`, and its label, if any, after one space. Lines
end with CRLF.

If the build already contains a `DOS.YML` at its root, its lines (separated
by CRLF, LF or CR) whose key begins with `input_pad_` or `input_wheel_`, is
a key `[machine]` sets, or is `run_input` when `input` is set, are removed,
as are padding lines (a number sign and nothing but spaces). Its other lines are kept in order, each ending with CRLF, followed
by the generated lines, then a padding line - a number sign, spaces and
CRLF - making the file's size a multiple of 4096 bytes (a whole 4096 more
when fewer than three remain), for the reason §8.3 gives.

#### 6.8.4 `DOSZ.ICO`

An ICO file. If `[icon]` `path` names an ICO file - one beginning with the
16-bit little-endian values `0`, `1` and an image count of at least `1` -
`DOSZ.ICO` is that file unchanged. If it names an image (below),
`DOSZ.ICO` is that image converted. Otherwise `path` MUST name a program,
and `DOSZ.ICO` is its icon group number `index` written as an ICO file.

An image is recognized by its first bytes: PNG (`89 50 4E 47 0D 0A 1A
0A`), GIF (`GIF87a` or `GIF89a`), JPEG (`FF D8 FF`) or BMP (`BM`; an
uncompressed one of 8, 24 or 32 bits per pixel). It is converted as
follows:

1. Its pixels - a GIF's first image, a PNG's samples as stored (colour
   space chunks ignored) - are taken as 8-bit red, green, blue and alpha,
   not premultiplied. A 16-bit sample keeps its high byte. A pixel without
   alpha is opaque (`255`).
2. If its width or height exceeds 256, it is reduced by the factor
   *k* = ceil(max(width, height) / 256), to ceil(width / *k*) by
   ceil(height / *k*) pixels. Output pixel (*x*, *y*) is made from the
   source pixels (*kx* + *i*, *ky* + *j*), 0 ≤ *i*, *j* < *k*, that
   exist: its alpha is the rounded mean of their alphas, and each colour
   channel the rounded mean of that channel weighted by alpha (the sum of
   channel × alpha over the sum of alpha), or `0` if every alpha is `0`.
   The rounded mean of a sum *s* over *n* is floor((2*s* + *n*) / 2*n*).
3. If it is not square, it is placed on a transparent square (all
   channels `0`) the size of its longer side, at offset
   floor((side - width) / 2), floor((side - height) / 2).
4. It is written as an ICO file of one 32-bit image of *n* × *n*
   pixels: the header (`0`, `1`, `1`); one entry (width and height as
   one byte each, `0` for 256; `0`; `0`; planes `1`; bit count `32`; the
   image data's length; its offset, `22`); then the image data: a
   40-byte bitmap header (`40`, *n*, 2*n*, planes `1`, bit count `32`,
   then 24 zero bytes), the pixel rows from the bottom up, each pixel as
   blue, green, red and alpha, then the mask rows from the bottom up,
   each padded with zero bits to a multiple of 4 bytes, a bit set (most
   significant bit first) where the pixel's alpha is `0`.

A program's icon groups are its resources of type `RT_GROUP_ICON` (14), in
the order its resource table lists them: for NE, the order of the type's
resource entries; for PE, the order of the type's entries in the resource
directory (named entries first, then IDs in ascending order), each entry's
first language. An icon group is a 6-byte header (`0`, `1`, count, as 16-bit
little-endian values) followed by count 14-byte entries; each entry's first
12 bytes describe an image and its last 2 bytes are the ID of the
`RT_ICON` (3) resource holding it.

The ICO file is the same 6-byte header, then one 16-byte entry per image,
then the images' data in entry order with no gaps. An entry is the group
entry's first 12 bytes, with the 32-bit size field at bytes 8-11 replaced
by the length of the `RT_ICON` resource, followed by the 32-bit offset of
the image's data from the start of the file. An image whose `RT_ICON`
resource does not exist is left out, and the count reduced to match.
Multi-byte values are little-endian.

## 7. Media identification

### 7.1 Purpose

Media are identified by the content of their tracks, not by file format, so
that different dumps of the same disc (e.g. BIN/CUE and ISO) are recognized as
the same media.

### 7.2 Normalized track hash

The normalized hash of a track is the SHA-1 of:

| Track type | Data hashed |
|---|---|
| Data | The 2048-byte user data of each sector from the track's INDEX 01, in order. For Mode 1 sectors, bytes 16–2063; for Mode 2 Form 1 sectors, bytes 24–2071; for sectors stored as 2048 bytes, the whole sector. |
| Audio | The 16-bit little-endian stereo PCM samples from the track's INDEX 01 to the end of the track. |

Pregap data (INDEX 00) is excluded.

### 7.3 Verification

When a manifest contains `[[source.media]]`, an implementation MUST look for
each media among the disc images collected for the build (§6.1): CUE sheets,
and ISO 9660 images as a single data track.

A disc image matches a media when it has the same number of tracks, each of
the same type, and every verifiable track's normalized hash equals the
declared `sha1`. A track is verifiable when its file stores the track's
content exactly: raw sectors (`BINARY`) or PCM samples (`WAVE`). A track in a
lossy audio file (e.g. Ogg Vorbis) cannot reproduce its hash; it MUST NOT be
compared, and an implementation SHOULD warn that it was not verified.

A media that no disc image matches is not found. An implementation MUST NOT
produce an archive if `[[extract]]` references a media that is not found, and
SHOULD warn about any other media that is not found.

## 8. Archive

### 8.1 Container

An archive MUST be a ZIP file. Entries MUST use the Store or Deflate
compression methods only. Files whose extension is listed in `store`, and
`.ogg` files, MUST be stored.

### 8.2 Deterministic structure

For reproducible output, an implementation MUST, for every entry (the
archive comment is exempt, §8.4):

- Order entries by path, comparing UTF-8 bytes.
- Set every entry's modification time to its source's modification time: a
  collected file's own timestamp, or, for a file extracted from media
  (§5.7), the timestamp recorded in the media's file system. An entry with
  no such source - a file generated by §6.8, or given directly by a
  `[[file]]` entry - MUST use 1980-01-01 00:00:00. The files of a disc
  image (§6.4) - its CUE sheet and every file it references, converted or
  not - MUST instead use the disc's date: the volume creation date and
  time in the primary volume descriptor (ECMA-119 §8.4.26) of its first
  data track, or 1980-01-01 00:00:00 if it has no data track, that track
  has no primary volume descriptor, or the date is not specified there.
  Modification times are recorded in UTC.
- Omit extra fields, except the ZIP64 extended information extra field
  (header ID `0x0001`) on an entry whose size, or whose local header's
  offset, is 4 GiB or more (0xFFFFFFFF) and so needs it, and set external
  attributes to zero.
- Write no directory entries: a directory exists only as part of the paths
  of the files in it.
- Name every entry by a path as §2 defines it.

A rewrite (§6.5) or text normalization (§6.6) changes an entry's content
without changing its source; its modification time is unaffected.

> A disc image file's own timestamp records when it was dumped, not
> anything about the disc. Taking the disc's date instead means two exact
> copies of a disc, dumped by different people at different times, build
> identical archives.

### 8.3 Embedded manifest

The archive MUST contain the manifest used for the build as `DOSZ.TOML`, with
`name` set to the effective name.

Its size SHOULD be a multiple of 4096 bytes: after the manifest, a padding
line - a number sign, spaces, and a line feed - of the length that makes it
one, a whole 4096 bytes more when fewer than two remain. An implementation
re-serializing a manifest removes such lines first.

> DOSBox Pure names an OS image game's D: save after the sizes, dates and
> paths of the files it shows on D:, `DOSZ.TOML` among them, and stores its
> sectors over a disk laid out from them. A manifest edit that keeps the
> padded size (a name, notes, `[ids]`, a boot setting) leaves both alone, so
> the save still applies.

### 8.4 Archive comment

The ZIP archive comment is not part of the archive's content: §8.2 does not
apply to it, it plays no part in equivalence (§9), and a reader MUST NOT
depend on it. An implementation MAY record build information there, for
example the effective name, the implementation and its version, and the
build date.

## 9. Equivalence

Two archives are equivalent if they contain the same set of entry paths and,
for every entry except `DOSZ.TOML`, entries produced by lossy audio
encoding and a `DOSZ.ICO` converted from a JPEG image (§6.8.4), identical
uncompressed content.

Lossy audio encoding is not required to be deterministic across encoder
versions, nor JPEG decoding across decoders. A recipe requiring full equivalence SHOULD set `audio = "wav"`.

## 10. Conformance

| Level | Requirements |
|---|---|
| Builder | §5, §6 except `[[extract]]`, `[icon]` `media` and §7, §8, §9 |
| Recipe | Builder, plus `[[extract]]`, `[[file]]`, `[icon]` `media` and §7 |

An implementation MUST state the conformance level it supports.

## 11. Validation

An implementation MUST reject a manifest that violates any of the following:

| Rule |
|---|
| `format` is `1`. |
| `name`, if set, is a file name on every system: 1 to 200 characters, no control character, none of `/ \ : * ? " < > \|`, no leading `.` or space, no trailing `.` or space, and not a device name (`CON`, `PRN`, `AUX`, `NUL`, `CONIN$`, `CONOUT$`, `COM1`-`COM9`, `LPT1`-`LPT9`, alone or before a `.`, in any case). |
| At most one of `exec`, `shell`, `os` is set. |
| `skip` is set only if one of `exec`, `shell`, `os` is set, and is not negative. |
| `input` is set only if one of `exec`, `shell`, `os` is set and `skip` is not, and is a sequence of characters and commands §5.3 defines. |
| `shell` and `os` contain no extension, no leading `/` and no `\`. |
| `parent` contains an extension and no `/`, none of `\ : * ? " < > \|`, and is not a device name (as for `name`). |
| `exec`, `shell`, `os`, `disc` and `parent` contain no control character (U+0000 to U+001F, U+007F): each becomes one line of `AUTOBOOT.DBP` or an entry name (§6.8). |
| Paths are relative and have no empty, `.` or `..` component and no `\` (§2). |
| `[[source.media]]` `id` values are unique. |
| `[[file]]` `path` values are unique, matched case-insensitively (§2). |
| `[[extract]]` `media` refers to an existing `id`. |
| `sha1` and `redump_sha1` values are 40 lowercase hexadecimal characters. |
| `audio` is `"ogg"` or `"wav"`. |
| `[[input.pad]]` has at most eight entries, and `wheel` at most 100 items. |
| Every `[[input.pad]]` binding string has one to four action names defined in §5.9, and a label as §5.9 allows. |
| A `wheel` item does not contain the action `wheel`. |
| `[icon]` has a `path`; `[icon]` `media`, if set, refers to an existing `id`; `index` is not negative. |
| Every `[machine]` value has §5.12's type and is one it allows; at most one CPU speed key is set. |
| Every `[ids]` value has §5.13's type and form. |
| `[install]`, if present, has at least one `[[install.step]]`, each with a non-empty `exec` with no control character (U+0000 to U+001F, U+007F); `input`, if set, is a sequence of characters and commands §5.3 and §5.14 define; `wait_for`, if set, is a non-empty file name with no control character, space, `\`, `/`, `:`, `*` or `?`, and `[boot]` `os` is set; `end_on_input`, if `true`, has an `input` that uses a mouse command; `timeout`, if set, is an integer from 1 to 3600; `media` lists each `[[source.media]]` `id` at most once and no other; `dir`, if set, lists folder paths with `/` that are not absolute and have no `..`; `expect`, if set, is 64 lower-case hexadecimal digits. |

An implementation MUST reject an archive build that would contain, under the
shell model, `WINDOWS/WIN.INI`, `WINDOWS/SYSTEM.INI`, `WINDOWS/PROGMAN.INI` or
`WINDOWS/*.GRP`, or, under the shell or OS image model, `DOSBOX.BAT`.
It MUST also reject a build in which flattening (§6.3) would give two entries
the same path, in which two entries' paths match (§2) or one entry's path
is a directory of another's (`GAME` beside `GAME/GAME.EXE`), and one whose `[icon]` `path` does not exist, or is neither an
ICO file, an image (§6.8.4) nor a program with an icon group numbered
`index`.

A `trim` pattern or `rewrite` rule that matches nothing SHOULD produce a
warning, as SHOULD a media that is not found or a track that is not verified
(§7.3), and a track checked against its `redump_sha1` that does not
reproduce it (§5.6).

## 12. Frontend requirements

Archives built under this specification assume the following DOSBox Pure core
options:

| Option | Value | Reason |
|---|---|---|
| `dosbox_pure_bootos_ramdisk` | `true` | OS images are shared and MUST NOT be modified, and every session starts from the same state. |
| `dosbox_pure_menu_time` | `0` | Exit when an auto-started program ends. |

With `bootos_ramdisk` set to `true` ("Discard"), changes to the OS image's
C: drive last only until the session ends; changes to the archive's own
files on D: are kept. A program that needs settings on C: (e.g. registry
entries) SHOULD have them restored at each startup by `WINDOWS.BAT`.

> **Note:** `diff` ("Save Difference Per Content") also leaves the image
> unmodified, but keeps C: changes per archive. They accumulate, and a
> session that ends without the guest OS shutting down leaves C: marked
> as not shut down cleanly, so the next session starts with recovery
> prompts (e.g. Windows' Safe Mode).

An OS image used with the OS image model MUST, at startup:

1. if `D:\WINDOWS.BAT` exists, run it, wait for it to finish, then shut the
   guest OS down;
2. otherwise, start a shell from which the user can run programs.

Such an OS image MUST NOT automatically run programs from a disc image when
it is mounted or the guest OS starts (e.g. Windows AutoRun).

`WINDOWS.BAT` SHOULD NOT shut the guest OS down itself, and SHOULD finish
only when the program it starts has ended.

A frontend that shows archives in a list MAY show an archive's root
`DOSZ.ICO` as its icon.

> DOSBox Pure does not hide `DOSZ.ICO`: like `DOSZ.TOML`, it is an ordinary
> file in the archive's root directory.

## 13. Runtime manifest

A runtime (a system shell or an OS image) MAY declare what it provides in a
runtime manifest, a TOML document under the same encoding rules as §5.1.
Without one, an implementation can only guess from the runtime's name, which
is wrong for a runtime that is not what its name says.

The runtime manifest of a system shell is the file `RUNTIME.TOML` in the
root of its archive. An OS image is not an archive, so its runtime manifest
is a file in the same directory named like the image without its extension,
followed by `.runtime.toml` (`Windows 98.vhd`: `Windows 98.runtime.toml`).
The names are matched case-insensitively. A runtime manifest is never named
`DOSZ.TOML`: that file is a build recipe (§5), this one describes a result.

| Key | Type | Meaning |
|---|---|---|
| `name` | string | REQUIRED. What the runtime is, for display, e.g. `Windows 98 SE`. |
| `provides` | array of strings | REQUIRED, at least one. Tags for what runs on it. |
| `license` | string | OPTIONAL. Under what terms the runtime is distributed. |
| `version` | string | OPTIONAL. Which release of the runtime this is, e.g. `0.3.1` or, for Windows, the build `4.10.2222`. Compared for equality only. |
| `redistributable` | boolean | OPTIONAL, `false` when absent. Whether the runtime's terms allow it to be included in an archive that is given to others (§13.2). |
| `machine` | table | OPTIONAL. Machine settings the runtime needs, with the keys and values of §5.12; see §13.3. |
| `longnames` | string | OPTIONAL. How the runtime reads long file names, which its DOS cannot show; see §13.4. |

A tag is lower case, begins with a letter or digit, and holds only letters,
digits, `.`, `_` and `-`; the same tag MUST NOT appear twice. A key not
defined here MUST be ignored, so that later versions can add keys.

These tags are defined:

| Tag | Provides |
|---|---|
| `dos` | DOS programs |
| `win31` | Windows 3.1 programs (16-bit, NE) |
| `win95` | Windows 95 programs (32-bit, PE, subsystem version 4.0) |
| `win98` | Windows 98 programs (32-bit, PE, subsystem version 4.10) |
| `winme` | Windows Me programs (32-bit, PE, subsystem version 4.90) |

`win98` implies `win95`, and `winme` implies both: a later Windows runs what
an earlier one does. No other implication is made, because a runtime that
implements less than the system it is named after cannot be assumed to cover
the rest: `win95` does not imply `win31`. A runtime
provides exactly what its tags and these implications give. Any other tag
is allowed and is carried unchanged; it provides nothing an implementation
can check, and runtimes with different custom tags MUST NOT be treated as
interchangeable.

An implementation that checks whether a runtime runs an archive's programs
MUST use the runtime manifest when there is one, and MAY guess from the
runtime's name only when there is none. A program needs the oldest of the
tags above that runs it, from its header: a runtime runs it if it provides
that tag or one that implies it. A DOS program needs no tag.

```toml
name = "Example Shell"
provides = ["win98", "win95"]
license = "MIT"
```

### 13.1 Version

`version` says which release a runtime is. An implementation MUST NOT order
versions or read meaning into them; it MAY show them and MUST treat two as
the same only when the strings are equal. An implementation that builds a
runtime from an operating system's files SHOULD take `version` from the
system itself, in this order: for Windows 95, 98 and Me the version resource
of `KERNEL32.DLL` in the system directory (the build, e.g. `4.10.2222`), and
for Windows 3.x the version resource of `KRNL386.EXE`; it SHOULD ask rather
than guess when none is found.

### 13.3 Machine settings

A runtime that needs a machine other than the frontend's default (a Windows
runtime that wants more memory than DOS programs do) MAY declare it in a
`[machine]` table, with the keys and value rules of §5.12; an invalid
table makes the runtime manifest invalid.

An implementation that builds an archive whose runtime (the `shell` or `os`
it names, or the one it embeds, §13.2) has such a table SHOULD treat the
table's keys as if the archive's own `[machine]` set them, except that a key
the archive's own `[machine]` sets wins. The result applies to `DOS.YML`
(§6.8.3) only: the manifest the archive embeds (§8.3) keeps just the
archive's own `[machine]`, so a rebuild from it reads the runtime again and
follows a changed runtime. A build that cannot find the runtime applies
nothing.

### 13.2 Embedded runtimes

A system shell is files merged onto C: (§4), so an archive MAY contain them
instead of naming the shell. An implementation MAY offer this as an option
of a build, and of a rebuild of an archive that names a shell (the manifest
has no key for it: the result is the archive's content, not a recipe).
Embedding is never the default. It:

1. resolves the shell as `shell` does, and fails if its runtime manifest is
   missing or does not have `redistributable = true` (see below);
2. adds the shell's files to the archive after §6.7, so that §6.3 and §6.6
   leave them as they are; the archive's own files replace the shell's of
   the same path (§2). The shell's `DOSZ.TOML` and `DOSZ.ICO` are not added.
   A shell file at another path the build writes itself (`AUTOBOOT.DBP`,
   `DOS.YML`, `PADMAP.DBP`, a parent marker) is an error;
3. writes the shell's runtime manifest as `RUNTIME.TOML` in the archive's
   root, which records the runtime and its `version`, with one `[[files]]`
   table appended for each file step 2 added, in path order. A `[[files]]`
   table has `path` (the file's path in the archive, §2), `size` (its size
   in bytes) and `crc32` (the CRC-32 of its content, as eight lower-case
   hexadecimal digits). A shell's own runtime manifest MUST NOT have
   `files`;
4. gives the archive the plain model (§4): the manifest the archive embeds
   (§8.3) has `exec` set to the first of `WINDOWS.BAT`, `AUTOEXEC.BAT` and
   `WINDOWS\WIN.COM` that the archive contains (as the shell model would
   start it) in place of `shell`, and fails if there is none.

The result is an ordinary archive: rebuilding it from its embedded manifest
gives the same archive, with nothing further to embed. An archive with a
root `RUNTIME.TOML` and no `shell` therefore says "this archive contains a
runtime, and it is this version": an implementation SHOULD show the
runtime's `name` and `version` for it.

An implementation MAY reverse embedding: it removes the root `RUNTIME.TOML`
and the files its `[[files]]` tables list, and sets `shell` again in place
of the `exec` that embedding wrote, naming the shell whose runtime manifest
has the `name` and `version` of the one removed. It MUST NOT remove a file
whose size or CRC-32 differs from its table, which is the archive's own, and
MUST NOT remove a file no table lists. It MUST fail if it cannot name a
shell. Replacing the runtime with another (an upgrade) MAY instead remove
the files at the replacement's paths whether they differ or not, since the
replacement brings its own.

An implementation MAY let a user embed a runtime whose manifest lacks
`redistributable = true` (e.g. an operating system the user installed), only
on an explicit request, and MUST then say so in the archive comment (§8.4)
so that the archive is not mistaken for one that can be distributed. It MUST
NOT do so by default.

### 13.4 Long names

A runtime whose DOS has no long file name API cannot show a program a name
that is not 8.3. It MAY declare in `longnames` how it finds such names. The
defined value is `cork-1`: the runtime reads the name map
`CORK\NAMES.MAP` in the root of C:, in the format of version 1 of the Cork
long-name specification, which defines the map, the short names and the
collision rule. A value not defined here MUST be ignored.

An implementation that builds an archive whose runtime (the `shell` it
names, or the one it embeds, §13.2) declares `cork-1` and which supports it
SHOULD, after §6.7 and before §13.2 adds the runtime's files:

1. restore long names: when the content has `CORK\NAMES.MAP`, replace every
   path the map lists, or lies under one it lists, by its long path, and
   remove the map, so that a rebuild of an archive built here follows the
   steps below again and gives the same archive;
2. give every file but the root files of §6.8 and the root `RUNTIME.TOML`
   short names as the Cork specification says, taking the files in path
   order (§8.2) so that the same content always gets the same names;
3. write the map as `CORK\NAMES.MAP`, and fail if step 1 cannot read the
   map the content has.

The manifest keeps long names: `[layout]` rules, `[[file]]` paths and the
other keys of §5 are written and applied to the long names, before this
step. A path that DOS itself reads (`exec`, a batch file) is read under its
short name and so SHOULD already be 8.3.

### 13.5 Install recipes

A runtime manifest MAY say how the runtime is made, so that an
implementation can rebuild it from install media the user owns. It does so
in one of two ways, and MUST NOT do both: an `[install]` recipe with its
media, or an `[image]` table for a runtime that is distributed ready made.
This section is a model of a recipe; what each step runs on is left to the
implementation, and the keys below are the whole of what is normative.

`[image]` has `sha1`, the SHA-1 of the image file as 40 lower-case
hexadecimal digits. An implementation MUST NOT accept an image whose
SHA-1 differs.

`[[source.media]]` entries identify the media a recipe installs from. They
have `id` (unique among them) and `label` as in §5.6, and a `files` array
of tables with `path` (a path on the medium, §2) and `sha1` (the SHA-1 of
that file's content, 40 lower-case hexadecimal digits), at least one. Two
rips of one disc differ as images, so the hashes are of files and not of
tracks (§7.2). A medium matches when every listed file is present with its
hash; an implementation MUST NOT use media that do not match. `tracks` as
in §5.6 MAY be given and MUST then be honoured as §7.3 says. Several
entries with the same `label` are alternative rips of one medium, and any
one of them suffices.

`[[install.ask]]` entries name values the user supplies when the recipe
runs: `name` (REQUIRED, a tag as §13), `label` (OPTIONAL, for display),
`secret` (boolean, `false` when absent). `[[install.step]]` entries are
executed in order, each with `do` naming its kind; an unknown kind makes the
recipe invalid:

| `do` | Keys | Effect |
|---|---|---|
| `boot` | `media`, `floppy` (OPTIONAL) | Start the machine from a boot floppy: the image at `floppy` on the medium `media`, or the medium's El Torito image. Its start script is rewritten so that it runs what the later steps need. |
| `copy` | `media`, `from`, `to` | Copy the directory `from` of the medium to `to` on C:. |
| `answers` | `file`, `format`, `set` | Write an answers file at `file` on C: of a format the implementation defines (`msbatch` for Microsoft's batch setup), from `set`, a table of values; a value of the form `${name}` is replaced by the asked value `name`. |
| `setup` | `command`, `args` | Run the setup program `command` (a path on C:) with the arguments `args`, an array of strings. |
| `shutdown` | | Arrange that the session ends when the installation does. |

A step that names a `media` which no `[[source.media]]` entry has, or a
`${name}` that no `[[install.ask]]` has, makes the recipe invalid. A
recipe MUST NOT contain a value for an ask: an asked value is never part
of a recipe.

An implementation MUST NOT write an asked value whose ask has `secret =
true` (a product key) to a log, to the runtime manifest of the result, or
to any file that is not removed when the installation ends, other than the
answers file it must give the setup program; it MUST remove that file
from the result when it is a part of the runtime's image.

The result is a runtime image with a runtime manifest (§13) that has a
`[provenance]` table: `recipe`, the SHA-1 of the recipe's text as 40
lower-case hexadecimal digits, and `media`, the `id`s and file hashes of
the media that matched, as `[[provenance.media]]` entries with `id` and
`files` as above. The provenance MUST NOT hold asked values, and an
implementation MUST NOT read meaning into it other than to offer a rebuild.
