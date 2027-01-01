# doszer

<img src="assets/doszer.svg" alt="" width="128" align="right">

**Turn a DOS or Windows 9x game into one file that plays like a ROM.**
Drop a game CD's image (or a floppy, a folder, a game's ZIP) on doszer's
window, and it comes out as a single `.dosz`: the game installed, its
discs verified against Redump, its CD audio compressed, its icon, its
controller mapping, and how it boots. Double-click it to play, or copy
it to RetroArch/RetroDECK, where it starts straight into the game - no
per-game frontend setup, no `dosbox.conf`, no install step on the
player's side.

## Why DOSZ?

An old PC game needs more than its files to run: an installer, CD images
in the right layout, a Windows install to boot, path fixes, a CPU speed,
a controller mapping - usually set up again in every frontend, on every
machine. A `.dosz` carries all of it in one ZIP that DOSBox Pure opens
directly, so a game is set up once, by whoever packages it, and plays
anywhere DOSBox Pure runs.

doszer is a desktop app with a built-in player
([DOSBox Pure](https://codeberg.org/schelling/dosbox-pure), embedded)
and a full command line behind it. It's the reference implementation of
the [DOSZ Manifest Specification](spec/MANIFEST.md): every archive
carries a `DOSZ.TOML` describing exactly how it was built, so it can be
checked, edited and rebuilt byte for byte.

| | |
|---|---|
| ![Dashboard](assets/screenshots/dashboard.png) | ![Library](assets/screenshots/library.png) |
| **Dashboard**: totals, problems, recent games and builds | **Library**: every game, its boot system, Redump verification, play time |
| ![Info](assets/screenshots/info.png) | ![Gamepad editor](assets/screenshots/gamepad.png) |
| **Info**: what an archive holds, its discs matched to Redump | **Gamepad editor**: a controller mapping shipped inside the archive |

## Features

### From disc to archive in one step

- **Drag and drop** a disc image (`.cue`, `.iso`, a zip of one), floppy
  image (`.img`, ImageDisk `.imd`), game ZIP or folder onto the window - or use Build > Import a
  disc - and doszer dumps, writes the manifest, runs the game's
  installer, picks the start program and builds the archive.
- **Unattended installs** (experimental; verified on one DOS installer, see
  `examples/hocus-pocus`): an `[install]` table in `DOSZ.TOML`
  types the installer's keystrokes headlessly and checks the result against a
  hash, or against a known-good archive (`install --expect-from FILE.dosz`;
  exit code 0 when it reproduces).
- **Install from discs without Windows** (`doszer replay`): replays a
  [Cork](https://github.com/DemiCloud/cork-install) install manifest from ISO
  or BIN/CUE images into a new folder, checking every disc, file and the result hash.
  `doszer make --cork MANIFEST` goes on to the finished archive; a manifest with `[meta] disc = true` also keeps the discs in it, for a game that checks for its CD. The window's Import a disc takes a manifest as a source.
- **Dump real CDs** with the embedded [redumper](https://github.com/superg/redumper)
  (resumable; works under WSL), and **floppies** (bad sectors retried).
  Import BIN/CUE or ISO from any ripper, with read-offset correction.
- **Redump verification** of every disc, from an embedded datfile kept
  up to date. Archives stay verifiable after conversion: doszer rebuilds
  the raw sectors (EDC/ECC, XA subheaders) from the ISO it stores.
  Installed games without a disc are identified by the
  [Pure DOS DAT](https://github.com/PureDOS/DAT).
- **Installers run in the embedded DOSBox Pure**; doszer reads what they
  wrote, picks the game's folder and extracts it. On Windows 9x it also
  carries over the registry keys and DLLs the installer added.
- **Smart defaults**: the boot system is chosen from the programs'
  executable headers (DOS, Windows 3.x, Windows 95/98), the start program
  from what was installed, the icon from `AUTORUN.INF` or the game's
  program, and MobyGames, PCGamingWiki and IGDB IDs from a built-in
  Wikidata snapshot.

### Windows games that just run

- **Three boot models**: no runtime (plain DOS), a shell (any environment on DOS), or an OS
  image (Windows 95/98) - shared by all games, never shipped in an archive.
- **Embedded runtimes**: `--embed` bundles a redistributable shell (such as
  Cork) into the game's archive; opt-in, on build and repack. Such archives
  show as "(static)" with the runtime's version; `repack --unembed` or
  `--shell` undoes or swaps it.
- **Long names for Cork**: a runtime that declares `longnames = "cork-1"` gets
  the game's files under 8.3 names plus `CORK/NAMES.MAP`, on build and repack.
- **Game-ready Windows**: `prepare` turns your Windows 3.1 install or
  Windows 98 image into one that starts the game, closes when it quits,
  skips Explorer and AutoRun, and has a black desktop.
- **Past launchers and setup screens**: keystrokes typed at startup
  (`[boot] input`), or on Windows 9x a helper that waits for the
  launcher's window and presses its button; a
  256-colour display switch for games that want it; `start --wait` keeps
  Windows up for launchers that return while the game runs on.

### What goes in the archive

- **Controller mappings** with labels and an action wheel, for
  gamepad-only devices like the Steam Deck. Map on a drawn controller,
  press buttons on a real one, or take a mapping made in-game.
- **Machine settings**: CPU speed or era, memory, video and sound card,
  MIDI and MT-32.
- **CD audio** as Ogg Vorbis or WAV; data tracks as ISO; discs named
  after the game.
- **Its own icon**, outside-database IDs, notes, and the manifest itself.
- **Parents and children**: shared files (a games pack, a common
  library) in a `.dosp` parent, with each game a small child archive.

### Reproducible, checkable, editable

- **Byte-identical builds**: same source, same doszer, same file. Two
  people dumping the same disc build the same archive.
- **Fast**: parallel maximum-level Deflate, concurrent hashing and
  conversion, unchanged entries copied through on repack.
- **Verify** an archive against its manifest and the specification;
  **lint** for what makes it worse (no icon, unidentified discs, a
  Windows too old for its programs, by what a shell declares in
  `RUNTIME.TOML`, or functions a shell's DLLs don't export); **info** for hashes, programs and
  what they need; **deps** for its parent chain and system files;
  **imports** for the Windows functions its programs call (cached).
- **Edit in place**: change the name, boot system, start program, CPU
  limit, icon or mapping in the window; `repack` rebuilds from the
  embedded manifest, `set` swaps an OS image or parent across many
  archives in seconds. Legacy `.dosz` files can be given a manifest.

### Play, organize, share

- **Built-in player**: the embedded DOSBox Pure core in its own window,
  with controllers, a status bar, fullscreen, fast-forward, screenshots
  and disc swapping. No RetroArch needed; saves are shared with RetroDECK.
- **Library window**: games as a list or grid with search and filters;
  pages for parents, Windows shells and images, source folders and saves;
  a dashboard flagging broken chains, missing systems and failed builds.
- **Export to a frontend's folders** (RetroDECK, or one plain folder):
  games into the right system folders, their parents beside them, OS
  images into `bios`, saves synced - or all of it into one ZIP.
- **Games folder layout**: one folder, or a subfolder per system, set
  once; builds land in the right one.
- **Run logs** of every build, with a redacted debug bundle to share.
- **Portable mode**, Windows file association, and structured output
  (`--format json`, `yaml`, `toml`, `csv`) for scripting.

## Quick start

`doszer` with no arguments opens the window. Drop a disc image on it,
or:

```sh
doszer make --from "Example Game.cue" "Example Game"   # image to archive
doszer make --drive E: --install "Example Game"        # a CD: dump, install, build
doszer run "Example Game.dosz"
```

Or step by step:

```sh
doszer dump    "Example Game"         # the CD into a source directory
doszer init    "Example Game"         # write DOSZ.TOML
doszer install "Example Game"         # run the installer, extract the result
doszer build   "Example Game"         # -> Example Game.dosz
doszer verify  "Example Game.dosz"
```

[examples/](examples/) holds complete manifests for real games.

## Documentation

Everything is in the [wiki](https://github.com/DemiCloud/doszer/wiki).

| | |
|---|---|
| [Getting started](https://github.com/DemiCloud/doszer/wiki/Getting-Started) | From a CD, image or folder to a `.dosz` |
| [Window](https://github.com/DemiCloud/doszer/wiki/Window) | The library, Info, Edit, building games |
| [Boot models](https://github.com/DemiCloud/doszer/wiki/Boot-Models) | No runtime, shell, OS image |
| [Dumping discs](https://github.com/DemiCloud/doszer/wiki/Dumping-Discs) | CDs, images, floppies, Redump |
| [Install](https://github.com/DemiCloud/doszer/wiki/Install) | Running installers, extracting the result |
| [Commands](https://github.com/DemiCloud/doszer/wiki/Commands) | Every command and option |
| [Gamepad mappings](https://github.com/DemiCloud/doszer/wiki/Gamepad-Mappings) | Controller mappings shipped in the archive |
| [Windows 9x OS image](https://github.com/DemiCloud/doszer/wiki/Windows-9x-OS-Image) | Preparing an image, getting past launchers |
| [Inspecting archives](https://github.com/DemiCloud/doszer/wiki/Inspecting-Archives) | `info`, `verify`, `lint` |
| [Configuration](https://github.com/DemiCloud/doszer/wiki/Configuration) | `config.toml`, default directories, portable mode |
| [Frontend setup](https://github.com/DemiCloud/doszer/wiki/Frontend-Setup) | RetroArch options, exporting to a frontend |
| [Specification](https://github.com/DemiCloud/doszer/wiki/Specification) | The manifest format, summarized |

## Requirements

- Linux (amd64, arm64; glibc 2.28+) or Windows (amd64). No macOS
  build: the core needs Apple's SDK.
- `ffmpeg` with `libvorbis`, for Ogg Vorbis CD audio (not needed with
  `audio = "wav"`)

DOSBox Pure, and redumper are embedded.

## Building

Go 1.24+; [zig](https://ziglang.org/) for the Linux cores, MinGW-w64 for
the Windows one.

```sh
make build   # -> build/doszer, with this host's DOSBox Pure core
make core-all  # the core for every platform (make release runs it)
make test
make release # -> dist/: binaries, checksums, a CycloneDX SBOM per binary
make help    # every target
```

Each release binary has an SBOM (`.cdx.json`) listing its Go modules and
the programs embedded in it.

## Status

Early development. Every command is implemented; see
[AGENTS.md](AGENTS.md) for what has been tested live.

## Credits

doszer exists for [DOSBox Pure](https://codeberg.org/schelling/dosbox-pure)
by Bernhard Schelling, the DOSBox-based libretro core and standalone
emulator its archives run in, and embeds a build of it. DOSBox Pure is
built on [DOSBox](https://www.dosbox.com/). Both are licensed under the
GNU General Public License, version 2 or later; their source is at those
links, and `make core` builds the embedded core from DOSBox Pure's 1.0
Preview 8 release tag. Thank you to Bernhard Schelling and the DOSBox
team.

`dump` runs [redumper](https://github.com/superg/redumper) (GNU General
Public License, version 3), embedded from its official release binaries;
its source is at that link.

`prepare shell` adds [RunExit](https://github.com/andshrew/RunExit) by
Steven Don and andshrew (MIT license), embedded from its official release
binary, with its licence. `prepare os` adds
[PRESSKEY](https://github.com/DemiCloud/presskey) and
[WAITEXE](https://github.com/DemiCloud/waitexe) (MIT license), embedded
the same way.

The built-in frontend also uses [DemiGlass](https://github.com/DemiCloud/DemiGlass) (window, audio,
gamepads) and
[purego](https://github.com/ebitengine/purego) (Apache 2.0), and follows
the [libretro](https://www.libretro.com/) API.

## Licence

GPL-2.0-or-later (`LICENSE`). Embedded programs keep their own licences,
listed under Credits.
