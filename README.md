# doszer

<img src="assets/doszer.svg" alt="" width="128" align="right">

Builds `.dosz` archives for [DOSBox Pure](https://codeberg.org/schelling/dosbox-pure)
from `DOSZ.TOML` manifests, so games run without per-game frontend
configuration. A manifest is a game's *doszier*: its IDs, discs, boot
and provenance, in one file.

doszer is the reference implementation of the
[DOSZ Manifest Specification](spec/MANIFEST.md) (conformance level:
Recipe). Documentation is in the [wiki](https://github.com/DemiCloud/doszer/wiki).

- **Dump** CDs with redumper, or import images, floppies and game
  archives, verified against Redump
- **Install** games from their own installers in the embedded DOSBox Pure,
  under DOS, a Windows 3.x shell or a Windows 9x image
- **Build** reproducible archives: same source, same doszer, same bytes
- **Verify**, lint and inspect archives; play them in the built-in player
  or the window; export them to RetroDECK

## Quick start

```sh
doszer make --drive E: --install "Example Game"     # dump, init, install, start, build
doszer make --from "Example Game.cue" "Example Game"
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

`doszer gui` (or `doszer` with no arguments) opens the window.
[examples/](examples/) holds complete manifests for real games.

## Documentation

| | |
|---|---|
| [Getting started](https://github.com/DemiCloud/doszer/wiki/Getting-Started) | From a CD, image or folder to a `.dosz` |
| [Boot models](https://github.com/DemiCloud/doszer/wiki/Boot-Models) | Plain DOS, Windows 3.x shell, Windows 9x image |
| [Commands](https://github.com/DemiCloud/doszer/wiki/Commands) | Every command and option |
| [Configuration](https://github.com/DemiCloud/doszer/wiki/Configuration) | `config.toml`, default directories, portable mode |
| [Gamepad mappings](https://github.com/DemiCloud/doszer/wiki/Gamepad-Mappings) | Controller mappings shipped in the archive |
| [Windows 9x OS image](https://github.com/DemiCloud/doszer/wiki/Windows-9x-OS-Image) | Preparing an image, getting past launchers |
| [Frontend setup](https://github.com/DemiCloud/doszer/wiki/Frontend-Setup) | RetroArch options, exporting to RetroDECK |

## Requirements

- Linux (amd64, arm64; glibc 2.28+, SDL2) or Windows (amd64). No macOS
  build: the core needs Apple's SDK.
- `ffmpeg` with `libvorbis`, for Ogg Vorbis CD audio (not needed with
  `audio = "wav"`)

DOSBox Pure, redumper and (on Windows) SDL are embedded.

## Building

Go 1.24+; [zig](https://ziglang.org/) for the Linux cores, MinGW-w64 for
the Windows one.

```sh
make build   # -> build/doszer, with this host's DOSBox Pure core
make core-all  # the core for every platform (make release runs it)
make test
make help    # every target
```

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
[PRESSKEY](https://github.com/DemiCloud/presskey) (MIT license), embedded
the same way.

The built-in frontend also uses [SDL](https://www.libsdl.org/) (zlib
license; its Windows DLLs are embedded) and
[purego](https://github.com/ebitengine/purego) (Apache 2.0), and follows
the [libretro](https://www.libretro.com/) API.
