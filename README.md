# doszer

<img src="assets/doszer.svg" alt="" width="128" align="right">

Builds `.dosz` archives for [DOSBox Pure](https://github.com/libretro/dosbox-pure)
from `DOSZ.TOML` manifests, so games run without per-game frontend
configuration. A manifest is a game's *doszier*: its IDs, discs, boot
and provenance, in one file.

`doszer` is the reference implementation of the
[DOSZ Manifest Specification](spec/MANIFEST.md).

Conformance level: Recipe.

## Status

Early development. Every command is implemented: `init`, `build`
(including `[[extract]]`, media identification (§7) and disc image
conversion (§6.4)), `install`, `run`, `repack`, `verify`, `prepare` and `version`
(doszer's version and the programs it embeds, with their sources).

## Requirements

- Go 1.24 or later, to build
- `ffmpeg` with `libvorbis`, for Ogg Vorbis audio tracks (not needed with
  `audio = "wav"`)
- For `install` and `run`: nothing on Windows; SDL2 (`libSDL2-2.0.so.0`,
  installed on most desktops and SteamOS) on Linux. doszer carries its own
  copy of the DOSBox Pure core (built by `make core`) and runs it in its
  own window. Releases are for Linux (amd64, arm64) and Windows (amd64);
  there is no macOS build, since the core needs Apple's SDK to build.
- To build the embedded core: [zig](https://ziglang.org/) for the Linux
  ones (`make core`), and MinGW-w64 for the Windows one (`make core-all`,
  which `make release` runs)

## Building

```bash
make build   # → build/doszer
make test
make help    # every target
```

## Commands

```
doszer dump    DIR [--drive DRIVE | --from FILE [--offset SAMPLES]] [--dat FILE]
doszer redump  [SHA1|FILE|IMAGE|FILE.dosz...] [--update] [--dat FILE] [--offset SAMPLES]
doszer make    --drive DRIVE | --from FILE... NAME [OUTPUT.dosz] [--install] [--start PROGRAM] [-n]
doszer make    DIR [OUTPUT.dosz]
doszer init    SOURCE [--os PATH | --shell PATH | --exec PATH | --boot MODEL] [--audio FMT] [--name NAME] [--no-media] [--no-icon] [--system-dir DIR] [-f]
doszer build   SOURCE [OUTPUT.dosz] [--name NAME] [--flatten] [-n] [--strict] [--ogg-quality N]
doszer install SOURCE [--dir PATH] [--from FILE [--content FILE] [--template FILE]] [-f] [-n] [--keep]
               [--os PATH] [--drive c|d] [--system-dir DIR] [--save-dir DIR]
doszer start   SOURCE [PROGRAM] [-f] [-n]
doszer run     FILE.dosz [--option KEY=VALUE...] [--system-dir DIR] [--save-dir DIR | --fresh]
doszer FILE.dosz | FILE | DIR
doszer manifest FILE.dosz
doszer convert FILE [--to dosp|dosz] [-n]
doszer child   PARENT [PROGRAM [OUTPUT.dosz]] [--name NAME] [-n] [-f]
doszer repack  INPUT.dosz [OUTPUT.dosz] [--manifest FILE] [--add PATH=FILE...] [--flatten] [-n] [--strict] [--ogg-quality N]
doszer pad     FILE.dosz [--from-save [--apply]] [--save-dir DIR]
doszer set     FILE.dosz... [--parent [OLD:]NEW | --no-parent] [--os [OLD:]NEW] [--shell [OLD:]NEW] [-n]
doszer verify  FILE.dosz... | --all [DIR...]
doszer lint    FILE... | --all [DIR...] [--system-dir DIR]
doszer info    FILE.dosz|SOURCE...
doszer deps    FILE... [--used-by] [--system-dir DIR]
doszer prepare shell SHELL OUTPUT [--add DIR...] [-n] [-f]
doszer prepare os    IMAGE OUTPUT [--add DIR...] [--reg FILE... | --no-reg] [-n] [-f]
doszer export  FILE... | --all [DIR...] [--to retrodeck|zip] [--dir DIR] [--systems LIST] [--overwrite] [--flat] [-n] [--system-dir DIR]
doszer logs    [RUN|SESSION|PATH...] [--transcript] [--export FILE.zip [--no-redact] [-f]] [--delete]
doszer env     [--system-dir DIR] [--save-dir DIR] [--rom-dir DIR]
doszer env portable [DIR] [--copy] [--from FILE] [-n] [-f]
doszer gui     [--rom-dir DIR] [--system-dir DIR] [--save-dir DIR]
doszer
doszer config  [get KEY | set KEY VALUE... | unset KEY | init [FILE] [--current] [-f]] [--file FILE]
doszer associate [--remove] [-n]
doszer version
```

Options are GNU-style: `-n`/`--dry-run`, `-f`/`--force` and `-h`/`--help`
have short forms (combinable, e.g. `-nf`); a long option's value may follow
it or be attached with `=` (`--name=NAME`); options may come before or after
arguments, and `--` ends them.

On a terminal, each command shows the step it's on with a spinner (and a
count where there is one, e.g. files written), then each finished step
with `✓`, or `✗` for the one that failed. Piped or redirected, only
results, warnings and errors are printed.

Every command takes `--format FMT`, named as in the sibling `romctl`:

| `FMT` | Output |
|---|---|
| `fancy` | Text, with the spinner and finished steps. Default on a terminal. |
| `plain` | The same text without them. Default when piped or redirected. |
| `json`, `yaml`, `toml` | `info`, `verify`, `lint`, `export`, `deps`, `set` and `version` only: the result, and nothing else, on standard output, for scripts. Several archives are a list under `archives`. |
| `csv` | The same as one row per archive (`info`: its single-valued fields) or program. |

Warnings and errors still go to standard error. A failed archive under a
structured format is in the result (`ok = false`, `errors`), and doszer
exits 1.

`env` shows what doszer finds on this machine: its configuration files,
DOSBox Pure's system and save directories and where each came from
(option, setting, `./system`, beside doszer, RetroDECK), the shells and
OS images DOSBox Pure would list (a dynamic VHD flagged: `install`
refuses one), whether `defaults.shell`, `defaults.os` and `install.os`
name images present here, the Redump datfiles, and ffmpeg. It describes
only this machine; archives may be played somewhere else.

`verify --all` checks every `.dosz` and `.dosp` under the given
directories (default: the current one), e.g. a collection after copying
it, and ends with a count; any failure makes it exit 1.

`lint` warns about what makes an archive worse without making it wrong,
each warning tagged with its check: `manifest` (none embedded, so
`repack` can't rebuild it), `icon` (no `DOSZ.ICO`; games only), `media`
(a disc image no `[[source.media]]` entry identifies), `audio` (CD audio
in WAV the manifest didn't ask for, where Ogg Vorbis is smaller), `chain` (a parent, shell or OS
image missing), `os` (its programs need a newer Windows than the one it
boots, judged by the image's name), `type` (a `.dosz` other archives use
as a parent with no programs of its own, or a `.dosp` nothing uses) and
`start` (no program to start: DOSBox Pure's start menu opens) and `pad`
(port 1 rebinds `l3` and binds `menu` nowhere, leaving DOSBox Pure's menu
out of the gamepad's reach; wheel items nothing opens, or a `wheel`
binding with no items; keyboard bindings without a label). It exits
0 whatever it finds.

| Command | Purpose |
|---|---|
| `init` | Write a commented `DOSZ.TOML` into the source. |
| `build` | Build an archive from a source. Writes only the output file. |
| `install` | Run an installer under DOSBox Pure and extract the chosen folder into the source. |
| `repack` | Rebuild an archive from its embedded manifest. |
| `set` | Change archives' parent, OS image or shell in place. |
| `verify` | Check archives against their embedded manifests and the specification. |
| `lint` | Warn about what makes archives worse without making them wrong. |
| `export` | Copy archives into RetroDECK's folders, with their parents, shell or OS image. |
| `info` | Show what an archive or source directory holds (below). |
| `env` | Show the directories, images and tools doszer finds on this machine. |
| `prepare` | Make a game-ready copy of a Windows 3.x shell or Windows 9x OS image (see "Preparing a shell", "Windows 9x OS image"). |

`info` shows an archive's size and two SHA-256 hashes:

- `SHA-256`: the file itself, as `sha256sum` prints it. Two builds of the
  same source by the same `doszer` are the same file; anything else,
  including an edit to the manifest's `notes`, changes it.
- `Content`: the files the archive gives DOSBox Pure, which is what the
  specification's equivalence compares (§9): every file but `DOSZ.TOML`.
  Editing `notes` or rebuilding with another `doszer` version (a new
  archive comment) leaves it alone; changing a game file, the boot model
  (`AUTOBOOT.DBP`) or a gamepad mapping changes it. It is the SHA-256 of
  `sha256sum`'s output for those files in byte-wise path order, so it can
  be checked without `doszer`: unzip the archive, then, in it,
  `find . -type f ! -name DOSZ.TOML | LC_ALL=C sort | sed 's|^./||' | xargs -d '\n' sha256sum | sha256sum`.
  An archive with Ogg Vorbis audio has a different content hash when
  built with a different encoder.

An archive with no disc for Redump to vouch for is identified by the
[Pure DOS DAT](https://github.com/PureDOS/DAT) instead, when its files
are one of its sets: every file of the set, by name (folders aside), size
and CRC-32, read from the archive's central directory (`PureDOS:` in
`info`, a PureDOS tag in the window where it would say Unverified). An
installed copy of The Ultimate Doom from its 1997 CD, for one, is
"Ultimate Doom, The (1995) (id Software)". The datfiles are fetched into
the user cache (`doszer/puredos/`) and refreshed weekly - by `info`, and
in the background by the window; without them, nothing is identified
this way. They state no redistribution terms, so doszer doesn't build
them in. Disc games are left to Redump: the Pure DOS DAT lists discs as
CHD images, which archives don't hold.

Both read the whole archive, so they are cached in the user cache
directory (`doszer/info/`, a small file per archive state): an archive
is hashed once, then `info`, `lint` and the window's Info read the
hashes back. A cache entry is named by the archive's size, modification
time and central directory (every entry's name, CRC-32, sizes, method,
date and offset) and comment, so a repack or any other change misses it
and the hashes are computed again; the window warms the cache for the
archives its own commands write. Deleting the folder is safe.

Then its name, boot model, parent chain (each parent looked for beside
the archive that names it), the number of programs and the oldest
system that runs them all (from their executable headers: DOS, then the
Windows version a Windows program asks for, e.g. Windows 3.1, Windows 95
or Windows 98), compression (deflated and stored files, sizes, ratio),
each disc image's tracks (data, audio as WAV, Ogg Vorbis or raw in a BIN) with the
`[[source.media]]` entry declaring it, its track hashes (§7.2) and any
Redump match recorded with them,
gamepad files, the manifest's `notes` and the archive comment. It reads;
`verify` checks.

Given a source directory, `info` shows what `init` and `build` start
from: its `DOSZ.TOML` if it has one, the programs and the system they
need (as `init` reads them, disc images included), its files and disc
images. No hashes or compression, since there's no archive yet, and the
manifest's trim, extract and conversions aren't applied.

Without `--exec`, `--shell` or `--os`, `init` picks the boot model from
what the game's programs need, read from their executable headers: the
programs installed in the source, or, if there are none, those on its disc
images. Installers and other helpers that come with a game (setup and
uninstall programs, AutoRun menus, DirectX, Acrobat Reader, registration
cards) don't count when there's anything else. DOS programs need nothing.
A game with both DOS and Windows programs has a DOS version, so it gets
the plain model too; `--shell` or `--os` choose the Windows version.
Windows 3.x programs get a shell, Windows 95 and 98 programs an OS image:
`defaults.shell` or `defaults.os` if configured, else the first of these
found in the system directory (any folder, as DOSBox Pure finds them):
`Windows 3.1`, `Windows 3.11`, `Win31`, `Win311`, `WFW311` for a shell;
`Windows 98 (games)`, `Windows 98`, `Win98`, `Windows 98 SE`, `Win98SE`,
then (if the programs don't need Windows 98) `Windows 95 (games)`,
`Windows 95`, `Win95` for an image. A configured name is used as it is,
whether or not this machine has it; a found one is said to be found
here, since the archive may be played elsewhere. `--boot dos`, `shell`
or `os` sets the model instead of the programs, still picking the shell
or image as above. It prints one line saying what it chose and why.

For the plain model, `init` also sets `exec` when one program stands out:
the only DOS program installed in the source once helpers (also DOS
extenders, sound setup, VESA tools, archivers, shareware catalogs and
order forms) are set aside, or of several, the only one named like its
folder or the game (`DESCENT2/DESCENT2.EXE`). If the game's own batch
file runs it (the shallowest batch file whose main command it is: the
last command no earlier line ran, so a driver loaded before the game and
unloaded after it doesn't count; e.g. one passing it arguments, as
Sierra's `sierra -o resource.cfg` does), `exec` is the batch file. A
batch file that pauses or runs a helper (an installer's "setup, then the
game" script) is never picked. Every part of the path must be an 8.3
name.

`--audio wav` writes `[pack] audio = "wav"`: larger than Ogg Vorbis, but
every track's hash stays verifiable. For a disc with audio tracks, `init`
says so on one line.

`init` also hashes every disc image (CUE sheet) in the source into
`[[source.media]]` entries (spec §7.2), labelled with the CUE sheet's name;
A CUE sheet with tracks in lossy audio files (Ogg) can't be hashed and is
skipped. `--no-media` skips this. A CUE image whose raw tracks match a
disc in Redump's datfile (the one `doszer redump` uses) also gets the
disc's Redump name (`redump_name`), link (`redump`) and each track's
Redump hash (`redump_sha1`): which Redump dump the archive's disc is,
shown by `info`. A built archive keeps a data track as 2048-byte sectors
and audio as WAV or Ogg Vorbis, but a data track's other sector bytes
follow from what it keeps: a Mode 1 sector's sync, header, EDC and ECC
from its address and data, and a Mode 2 (CD-ROM XA) sector's subheader
from the disc's own file system too (which sectors end a file, a
directory, a path table). So `verify` rebuilds the raw tracks, both ways
for a data track, and checks them against `redump_sha1`, warning about
any that differ (spec §5.6). Audio needs WAV whose pregap was silent:
`--audio wav` keeps a disc checkable; Ogg Vorbis tracks can't be checked. `doszer redump
FILE.dosz` looks an archive's discs up in Redump's datfile the same way,
whatever its manifest records.

`build` and `repack` check each `[[source.media]]` entry against the disc
images in the build (spec §7.3). Tracks stored as Ogg can't be checked and
are skipped with a warning; use `audio = "wav"` to keep a disc fully
verifiable. A disc that isn't found fails the build only when `[[extract]]`
reads from it, and is otherwise a warning (a failure under `--strict`).

`build` and `repack` record the game's name, the `doszer` version and
this project's URL in the ZIP comment, which `unzip -z` and most archive
tools show. It is outside the specification's reproducibility rules
(§8.4), and `verify` ignores it. It holds no date, so building the same
source twice with the same `doszer` gives the same file.

Paths match case-insensitively (spec §2), so two source files or archive
entries whose paths differ only in case are one file: `build` and `repack`
keep the one that sorts last (e.g. `readme.txt` over `README.TXT`) and
warn (a failure under `--strict`). A `[[file]]` entry replaces a file at
its path whatever the case.

Every path in a manifest and every entry name in an archive is `/`
separated, with no empty, `.` or `..` component and no `\` (spec §2,
§8.2): `GAME/./X.TXT`, `GAME//X.TXT` or a trailing `/` is rejected, not
cleaned up. `[[extract]] from = "/"` names the disc's root directory.
`build` rejects a source file whose name contains a `\`. `repack` reads
a legacy archive's entry names as paths: `GAME\X.TXT` (written by some
Windows tools), `./GAME/X.TXT` and `/GAME/X.TXT` become `GAME/X.TXT`,
and an entry outside the archive (`../X.TXT`) or two entries naming the
same path are an error.

`set` changes archives' parent, OS image or shell in place, e.g. after
renaming a parent archive or an image in the system directory:

```
doszer set --os 'dosbox_pure/Win98:dosbox_pure/Windows 98' *.dosz
doszer set --parent 'Base Game (v2).dosz' 'Expansion.dosz'
doszer set *.dosz        # show each archive's settings
```

`OLD:NEW` changes only archives where the setting is `OLD` now (exactly,
as DOSBox Pure matches names); a bare `NEW` changes every archive the
setting applies to: `--os` only those booting an OS image, `--shell`
only those booting a shell. Only the embedded manifest and the files that
follow from it (`AUTOBOOT.DBP`, the parent marker) are rewritten; every
other entry is copied through, so it takes seconds whatever the archive's
size, and the result is what `repack` would make from the edited manifest.
Neither `build`, `repack` nor `set` writes an empty root `.parent` file
other than the manifest's parent marker: DOSBox Pure refuses an archive
with two.

`build`, `repack` and `set` warn, on one line, when the `boot.shell` or
`boot.os` an archive names isn't in the system directory here (or only
in a different case: DOSBox Pure matches names exactly). It's only a
warning, and nothing is said without a system directory: archives may be
built on one machine and played on another.

The default output is `<name>.dosz` in the current directory. `--name`
overrides the manifest's `name`, which defaults to the source directory name.
An output inside the source (a build run from the source directory) is not
collected into the next build: it is replaced.

`build --dry-run` prints the planned trim, flatten, media conversion and
rewrite operations without writing anything. For every path changed by flattening, it searches
files up to 8 MB for references, suggests `[[layout.rewrite]]` rules, and
reports references in binary files (containing a NUL byte) that cannot be
rewritten. A rewrite rule applies to any file without a NUL byte that its
`files` patterns name, e.g. an INI-style `RESOURCE.CFG` (spec §6.5).

`build --flatten` (and `repack --flatten`) turns flattening on and
records what it did in the archive's manifest: `flatten = true`, those
suggested rewrite rules, and `boot.exec`, `boot.disc` and the icon path
moved to where their files went. An installer's `C:\DYNAMIX\BAKCD` becomes
`C:\BAKCD`, its `RESOURCE.CFG`'s `directory = \DYNAMIX\BAKCD` too.
Binary files naming the old path are warned about, not changed. The
window flattens by default (Flatten folders, in Import a disc, Build a
folder and Edit).

## Dumping and verifying discs

`dump` reads a CD with redumper into `DIR`, as `disc<N>.cue` and its
track files. redumper's work files (an image of the raw disc and its
state) are kept beside `DIR`, in `.<DIR>.doszer-dump`, until the dump is
done, so a failed or interrupted dump resumes, re-reading only what's
missing; its log is kept in `doszer/dumps` in the user cache directory.
A drive that can't read the lead-out can't read the last few samples a
positive read offset shifts into it: the dump is finished with them left
as zeros, as they almost always are on the disc, and reported.

The dump is then checked against Redump's IBM PC datfile, matching every
track's size and SHA-1: `Verified`, or the closest disc and the tracks
that differ, or no match (a bad dump, or a disc not in Redump yet). The
datfile is, in order: `--dat`/`build.redump_dat` (any Logiqx datfile); a copy
fetched from redump.info (Redump's home since it left redump.org) at
most weekly and cached in the user cache directory; the snapshot built
into doszer (`make dat`). Its discs carry their Redump IDs, so a match
links straight to the disc's page (`https://redump.info/disc/<id>/`);
the window opens it from a game's Info and from a log's
disc and dump sections - an older manifest's redump.org link is
followed to redump.info, by the disc's name if need be. `doszer redump`
shows which is in use, `--update` fetches the current one, and given
SHA-1s, track files, a disc image (a CUE sheet, or a zip of one) or an
archive (its discs rebuilt as Redump has them) it looks them up.

### From an existing image

`dump --from FILE` takes a disc image you already have instead of a
drive: a CUE sheet with its BIN (or WAV) files in any layout, a bare ISO
(one Mode 1 data track), or a zip holding them, as Redump-style downloads
come. It writes the same
`disc<N>.cue` and track files a dump of the disc would - one raw file per
track, each from its pregap to the next track's, `PREGAP` silence filled
in as zeros - and checks them against Redump the same way. The image
itself is left alone. From there on, `init`, `install` and `build` can't
tell an imported disc from a dumped one: two exact copies of a disc,
however each was made, build byte-identical archives (§8.2 dates a disc
image's files by the disc's own volume creation date, not the dump's).

A floppy image (`.img`, `.ima`, `.vfd`; a FAT disk of a size DOSBox Pure
mounts) is copied into the source as it is: DOSBox Pure mounts the first
floppy image in the content as A:, so an installer runs from there.

`dump --floppy DRIVE` reads a floppy disk to `disk<N>.img` in the source
(`A:` on Windows; `/dev/fd0`, or a USB drive's `/dev/sdX`, on Linux; under
WSL, use `doszer.exe` or attach the drive with usbipd). A track that fails
is read again sector by sector, five times each; a sector still
unreadable is left as zeros and named. It prints the image's SHA-1, and
warns of a size DOSBox Pure doesn't mount as a floppy or a disk without a
FAT file system (copy protected, or not DOS's). `make --floppy` and Build
> Import a disc take floppy drives too.

With a floppy datfile - `--floppy-dat FILE` or `build.floppy_dat`, any
Logiqx datfile, e.g. [TOSEC](https://www.tosecdev.org/)'s
`IBM PC Compatibles - Games - [IMG]` - `dump --floppy` and `dump --from`
a floppy image look the image up by its SHA-1 and say which disk it is
(`Matches ...`) or that the datfile doesn't have it, recorded in the run's
log. TOSEC publishes its datfiles as one pack and states no
redistribution terms, so doszer neither fetches nor builds one in.

A game's archive - a `.zip` of its installed files, as DOSBox game packs
come, or a `.dosz` without a valid manifest (none, one that isn't
valid, or one in an older format) - is extracted into the source, each
file with the date the archive records for it; `init` and `build` then
give it a valid manifest. A zip holding exactly one CUE sheet is a disc
image instead; an archive with a valid manifest is refused: `repack`
rebuilds it as it is.

Rippers other than redumper (ImgBurn, for one) don't correct the drive's
read offset, so every audio sample sits that many samples off and audio
tracks don't match Redump; data tracks are unaffected. `--offset SAMPLES`
corrects it: the drive's read offset, as redumper's log prints it for the
same drive (`read offset: +6`) or AccurateRip's drive list gives it. `doszer
redump --offset SAMPLES IMAGE` checks an image the same way without
importing it.

A worn disc that won't read cleanly in one drive may in another, or with
another program: check each image with `doszer redump` and import the one
that verifies.

## Media conversion

`build` and `repack` convert every disc image in the build (spec §6.4):
data tracks become ISO images, audio tracks stored as raw CD-DA become Ogg
Vorbis or WAV, and the CUE sheet is rewritten to match. Implementation
details:

- Ogg Vorbis is encoded by `ffmpeg`'s `libvorbis` at `build.ogg_quality`
  (default 6; see Configuration), with `-fflags +bitexact -flags +bitexact`
  so the same `ffmpeg` and `libvorbis` versions produce identical files.
  WAV files are written directly.
- Tracks are encoded in parallel, one per CPU, and written to a temporary
  `.doszer-build-*` directory next to the output archive, removed when the
  build ends. A data track `[[extract]]` reads from is read in place if
  it is already 2048-byte sectors (an ISO, or a `MODE1/2048` BIN), else
  copied to a temporary `.doszer-media-*.iso` file there while it is
  being identified.
- Disc images inside an archive being repacked are streamed, not loaded
  into memory.
- A CUE sheet whose referenced files aren't all in the build, or that uses
  `MOTOROLA` (big-endian) files, is left unconverted with a warning
  (a failure under `--strict`).
- Audio already encoded (any CUE `FILE` type other than `BINARY`) is kept
  as it is, even if `[pack].audio` asks for the other encoding.
- `verify` reports a CUE sheet that §6.4 would still change, and warns
  about a `[[source.media]]` entry the archive's disc images don't match.

## Icon

`[icon]` (spec §5.11) gives an archive an icon, written as `DOSZ.ICO` in
its root: an ICO file; a PNG, GIF, JPEG or BMP image, converted (at most
256 pixels a side, centred on a transparent square); or a Windows
program's icon (NE or PE resources; `index` picks one of several), from
the build or, with `media`, straight
from a disc without adding the file to the archive:

```toml
[icon]
media = "disc1"
path  = "AUTORUN.ICO"
```

`init` fills it in: the icon an `AUTORUN.INF` names (in the source's root
or on a disc), else the icon of the Windows program named after its
folder or the game. `--no-icon` leaves it out. `info` shows an archive's
icon sizes, and doszer's window shows the icon in its game list.

## Machine settings

`[machine]` (spec §5.12) sets the emulated machine for a game that needs
other than DOSBox Pure's defaults - a speed for a game that runs too fast,
more or less memory, another sound or video card. doszer writes it to
`DOS.YML` in the archive's root, which DOSBox Pure applies at startup, in
RetroArch as in doszer's own player:

```toml
[machine]
cpu_max_year = 1995      # at most the speed of a 1995 PC
mem_ems      = false
sound_card   = "sbpro2"
sound_midi   = true
```

The keys are `DOS.YML`'s own: `cpu_type`; one speed - `cpu_cycles`,
`cpu_hz` (kHz), `cpu_year`, or a `cpu_max_` one, a limit the speed adjusts
below; `mem_size`, `video_memory` (KB, multiples of 1024), `mem_xms`,
`mem_ems`, `mem_umb`, `mem_doslimit`; `video_card`, `video_voodoo`,
`video_cga_composite`; `sound_card`, `sound_port`, `sound_irq`,
`sound_dma`, `sound_hdma`, `sound_midi`/`sound_mt32`/`sound_sc55` (`true`,
`false` or a soundfont or ROM set's name), `sound_gus`, `sound_tandy`;
`volume_sb`, `volume_midi`, `volume_adlib`, `volume_speaker`,
`volume_cdrom`, `volume_other` (percent, 100 unchanged). A source's own
`DOS.YML` keeps its other lines; the keys `[machine]` sets replace its
own. Settings that need it restart the machine once at startup.

## Game identifiers

`[ids]` (spec §5.13) records the game in outside databases, so a frontend
links straight to its pages - doszer's Info does - instead of searching
by name:

```toml
[ids]
wikidata     = "Q389138"
mobygames    = 695                  # mobygames.com/game/695/
pcgamingwiki = "Betrayal_in_Antara"
igdb         = "betrayal-in-antara"
```

Wikidata records the other three for many games (properties P11688,
P6337 and P5794). `init` fills `[ids]` in from a snapshot of Wikidata
built into doszer (CC0; about 4,900 DOS, Windows 3.x and Windows games up
to 2001 with a MobyGames ID, `make wikidata` refreshes it): the first of
the game's name and its first disc's Redump name, region tags removed,
that exactly one game has - "Ultimate Doom, The (USA, Europe) ..." is
The Ultimate Doom. A title several games share is left for you to fill
in, and `--no-ids` skips the lookup. For an archive built without them,
the window's Info links the snapshot's match and offers Save IDs, which
writes them into its manifest (`repack --manifest`).

## Gamepad mappings

An archive can ship its own controller mapping, so a game is playable on a
gamepad-only device (e.g. a Steam Deck or Steam Machine) with no setup.
Without one, DOSBox Pure uses its built-in mapping for games it
recognizes, else generic keyboard keys. Give one `[[input.pad]]` per
controller port (spec §5.9):

```toml
[[input.pad]]
b            = "space Fire"          # action, then an optional label
a            = "leftctrl+enter Use"  # up to 4 actions pressed together
start        = "esc Menu"
lstick_up    = "up"
lstick_down  = "down"
lstick_left  = "left"
lstick_right = "right"
rstick_left  = "mouse_move_left"     # mouse moves with the stick
rstick_right = "mouse_move_right"
rstick_up    = "mouse_move_up"
rstick_down  = "mouse_move_down"
r2           = "mouse_left_click"
r            = "wheel"               # hold for the action wheel
wheel        = ["f1 Help", "f5 Save", "f9 Load"]
```

Controls use libretro's RetroPad names, which are positions, not the
letters printed on the buttons:

| RetroPad | Steam Deck / Xbox | PlayStation |
|---|---|---|
| `b` (bottom) | A | Cross |
| `a` (right) | B | Circle |
| `y` (left) | X | Square |
| `x` (top) | Y | Triangle |
| `l`, `r` / `l2`, `r2` | LB, RB / LT, RT | L1, R1 / L2, R2 |
| `l3`, `r3` | stick clicks | L3, R3 |
| `select`, `start` | View, Menu | Share, Options |

The Deck's back buttons (L4/R4/L5/R5) aren't RetroPad controls: bind them
to one of the above in Steam Input.

`build` writes the mapping as `PADMAP.DBP`, the file DOSBox Pure's own
Controller Mapper saves, and port 1's mapping again as `input_pad_` lines
in `DOS.YML` (spec §6.8). DOSBox Pure uses `PADMAP.DBP`; `DOS.YML` adds the
labels, shown in the Controller Mapper and the action wheel, and is what
port 1 falls back to if a player resets their mapping. A stick axis is one
binding there, so its two directions show one joined label
(`lstick_up = "up Forward"` and `lstick_down = "down Backward"` both show
"Forward / Backward"). A player's own
changes are saved to their save file, over the archive's. Lines of a
`DOS.YML` already in the source other than `input_pad_`/`input_wheel_` are
kept.

L3 opens DOSBox Pure's menu and on-screen keyboard unless the mapping binds
it (`Input > Use L3 Button to Show Menu`). Bind `menu` to another control
to keep that if L3 is needed for something else. `hold_port2` makes a
control a shift key: while it's held, the pad uses `[[input.pad]]` #2's
mapping, doubling the controls one pad has.

To make a mapping by playing, map the game's controls in DOSBox Pure's
Controller Mapper (its menu, in the game), then take them back:
`doszer pad --from-save FILE.dosz` reads the mapping the mapper saved
(`PADMAP.DBP` in `<save dir>/<content>.pure.zip`) as `[[input.pad]]`,
each binding labelled as the manifest or the archive's `DOS.YML` labels
the same actions, and `--apply` writes it into the archive's manifest.
`doszer pad FILE.dosz` prints the manifest's own.

In the window, a game's menu > Gamepad edits `[[input.pad]]` a port at a
time: every control's binding listed by group down both sides
(triggers and bumpers, sticks, D-pad, face buttons, View and Menu), a
drawn controller between them - an Xbox controller, or a Steam
Controller - and the binding being edited below it. Click a control or
its row, then type its binding or build it with Add action (DOSBox
Pure's keys, mouse, joystick and frontend actions, grouped) or Press
key (the next key pressed, Esc included; Press key again cancels),
with the label it should show. The controller's names are its own (A is the
bottom face button, the manifest's `b`); the editor names the key. The
action wheel's items are listed under it (scrolled with the mouse
wheel); Preview shows them round a circle as DOSBox Pure lays its wheel
out, the first at the top, clockwise. Import (or dropping files on
the editor) takes a mapping from a `DOSZ.TOML`, a `PADMAP.DBP`, a
`DOS.YML` or an archive holding them; a `PADMAP.DBP` and a `DOS.YML`
together make one labelled mapping, in either order. From save takes
the mapping made in the Controller Mapper, as `doszer pad --from-save`
does; Save repacks the archive with it.

In RetroArch, each port's device type (Quick Menu, Controls) must be the
default, "Use Gamepad Mapper" (it may show as `[Pad Mapper] ...`); a preset
there ignores the archive's mapping for that port.

## Boot models

Every archive runs one of three ways (specification §4). Pick by what the
game needs, from its box, manual or installer:

| The game needs | Boot model | Manifest | The game's files are on |
|---|---|---|---|
| DOS | Plain | `exec` = program to start, or nothing (start menu) | C: |
| An environment that runs on DOS, e.g. Windows 3.x | Shell | `shell` = the shell's path | C:, merged with the shell |
| An operating system that boots itself, e.g. Windows 95 or 98 | OS image | `os` = the image's path | D: |

- **Plain**: DOSBox Pure's built-in DOS, nothing else needed. Most DOS
  games.
- **Shell**: a `.dosz` of files laid under C: and run by the built-in DOS,
  e.g. a Windows 3.x installation shared by several games. It starts
  `C:\WINDOWS.BAT`, else `C:\AUTOEXEC.BAT`, else `C:\WINDOWS\WIN.COM`.
- **OS image**: a hard disk image (`.vhd`/`.img`) with an installed
  operating system, which boots itself. Windows 95 and 98 have to be
  images, not shells: they start from their own DOS, which has to boot
  from a disk. So does a game that needs a real MS-DOS rather than
  DOSBox's.

Shells and images aren't part of an archive. Each player provides their
own, in the frontend's system directory; `shell` and `os` give its path
there, without extension, and are the same for every game that uses it.

A CD with both a DOS and a Windows version can use either; the DOS
version needs nothing beyond DOSBox Pure.

## Example

```bash
mkdir "Example Game"
# copy the game's files and disc images into it
doszer init --os path/to/image "Example Game"
# edit Example Game/DOSZ.TOML
doszer build --dry-run "Example Game"
doszer build "Example Game"
```

[examples/](examples/) holds complete manifests for real games:
[Betrayal in Antara](examples/betrayal-in-antara/DOSZ.TOML), a Windows 95
game under an OS image, with trimming, flattening, rewrites, a startup
`WINDOWS.BAT` and its discs identified by track hash; and
[King's Quest VII](examples/kings-quest-vii/DOSZ.TOML), a DOS game
installed from CD under the plain model.

## Make

`doszer make` runs a whole build, as the window's Build > Import a disc
and Build a folder do - the same commands, in order, as one session in
the logs:

```bash
doszer make --drive E: --install "Example Game"         # a CD: dump, init, install, start, build
doszer make --from "Example Game (Disc 1).cue" --from "Example Game (Disc 2).cue" "Example Game"
doszer make --from DOSBOX_EXAMPLE.ZIP "Example Game"    # a game's archive: extract, init, build
doszer make /path/to/Example\ Game                       # a folder, built where it is
```

From a drive or files, the game goes into a source folder named after it
in `paths.sources` (kept), or a temporary one (removed after). The
archive goes to OUTPUT, else `NAME.dosz` in the ROM folder; an archive
that already has a manifest is repacked there as it is. On a terminal,
`make` waits where the window does - for the next disc, before the
install session, for the folder to keep when the setup changed several,
and for the program the game starts with (the likely one the default);
without one it takes the likely choices, and fails where only a flag
(`--dir`, `--start`) can decide. `-n` prints the commands it would run
first.

## From a CD to a .dosz

The steps `make` runs, one by one. A DOS game that installs from CD, start to finish, under the plain model
(see "Boot models" for the others). This assumes a disc you own.
[examples/kings-quest-vii](examples/kings-quest-vii/DOSZ.TOML) is the
result for one.

`install` needs no setup: it runs DOSBox Pure in a window of its own.

1. **Dump the disc** with the CD in the drive:

   ```bash
   doszer dump "Example Game"
   ```

   This writes `disc1.cue` and its tracks to `Example Game/`; run it again
   with the next disc of a multi-disc game. doszer carries
   [redumper](https://github.com/superg/redumper), which corrects the
   drive's read offset, so the dump matches anyone else's of the same disc,
   and then checks it against [Redump](https://redump.info)'s database:
   `Verified` means every track matches a disc others have dumped and
   cross-checked, so the dump is exact. Under WSL it runs the Windows
   redumper, since WSL can't reach optical drives; `--drive E:` picks a
   drive. An interrupted or failed dump resumes where it stopped when run
   again. A BIN/CUE or ISO from any other ripping tool works too
   (`doszer redump disc.cue` checks it). File names don't matter: `build`
   renames the disc after the game.

2. **Write a manifest:**

   ```bash
   doszer init "Example Game"
   ```

   It identifies the disc by its content, so later builds can check they
   have the right one.

3. **Install the game:**

   ```bash
   doszer install "Example Game"
   ```

   DOSBox Pure starts with the CD mounted as `D:`. Its start menu lists
   every program on the CD, the first alphabetically selected (often a
   Windows `AUTORUN.EXE`, which does nothing under DOS). `install` prints
   the installer it found (`Installer: D:\GAME\INSTALL.BAT`): an
   `INSTALL` or `SETUP` program the session can run, a batch file only
   if the first program it calls is beside it. Pick it in the start menu,
   or go to the command line and run it. Install to `C:` and keep the
   default folder.
   - Sound: DOSBox Pure emulates a Sound Blaster 16 at address 220, IRQ 7,
     DMA 1 (high DMA 5); General MIDI (MPU-401 at 330) only once a MIDI
     soundfont or device is chosen in its settings.
   - If the installer offers to copy game data from the CD to the hard
     disk for speed, choose the least: in the archive, the CD and the hard
     disk are the same file, so a copy only makes it bigger.
   - Errors from commands DOSBox doesn't have (e.g. `Illegal command:
     mode.`) are usually harmless; the installer carries on.
   - Note how the installer says to start the game.

   Start the game once if you like, then close DOSBox Pure.
   `doszer`
   copies the folder the installer created (e.g. `C:\GAME`) into
   `Example Game/GAME/`.

4. **Check the startup program.** `install` lists the batch files and
   programs the installer wrote, and sets the one that stands out, by
   `init`'s rule, as `exec` in `Example Game/DOSZ.TOML`:

   ```
   Programs installed:
     C:\GAME\GAME.BAT
     C:\GAME\GAME.EXE
     C:\GAME\SETUP.EXE
   Set boot.exec = 'C:\GAME\GAME.BAT' in DOSZ.TOML
   ```

   Otherwise, set it yourself to what the installer said to run:

   ```toml
   [boot]
   exec = 'C:\GAME\GAME.EXE'
   ```

   Keep the folder where it is: installers write their own path (and the
   CD's drive letter, `D:`) into the game's batch and configuration files.

5. **Build and check:**

   ```bash
   doszer build --dry-run "Example Game"
   doszer build "Example Game"
   doszer verify "Example Game.dosz"
   ```

6. **Play:** put `Example Game.dosz` with your other DOSBox Pure content.
   It starts the game directly.

## Configuration

Every setting can be given as a flag. Precedence, highest first:

1. Command-line flags
2. `<source>/DOSZ.TOML`'s `[x-doszer]` table (per-game settings)
3. The config file: `config.toml` beside the doszer executable if there
   is one (portable mode), else `$XDG_CONFIG_HOME/doszer/config.toml`
   (default `~/.config/doszer/config.toml`, and `%APPDATA%\doszer\config.toml`
   on Windows)
4. Built-in defaults

Only folders doszer owns are read: a `config.toml` in the working
directory belongs to some other program. The config file groups the
settings in tables. A relative path is relative to the file that sets
it:

```toml
[paths]
roms   = "/path/to/roms"           # archives the window lists; or a list:
                                   # roms = ["/path/to/roms", "/other/roms"]
system = "/path/to/system"         # DOSBox Pure's system directory (OS images, shells)
saves  = "/path/to/saves"          # DOSBox Pure's save directory
sources = "/path/to/sources"       # where the window keeps the discs it dumps

[defaults]
os    = "dosbox_pure/Windows 98 (games)" # init's OS image for Windows 9x games
shell = "dosbox_pure/Windows 3.1"        # init's shell for Windows 3.x games

[build]
ogg_quality = 6
redump_dat  = "/path/to/datfile.dat"     # dump and redump check against it instead of Redump's
floppy_dat  = "/path/to/tosec.dat"       # dump identifies floppy images by it

[install.os]                       # image install sessions boot, by boot.os
"path/to/image" = "path/to/install-image"

[install.templates]                # pristine OS images used by install
"path/to/image" = "/path/to/image.template"
```

A manifest overrides them the same way, under `[x-doszer]` (spec §5.10's
extension-key namespace, so the manifest schema doesn't reject it):

```toml
[x-doszer.build]
ogg_quality = 10
```

Unset directories have defaults, the first that exists:

| Setting | Defaults |
|---|---|
| `paths.roms` | `./roms`, `roms/` beside doszer, RetroDECK's `roms_path` (whose `dos/`, `windows3x/`, `windows9x/` are found within: every folder is searched at any depth) |
| `paths.system` | `./system`, `system/` beside doszer, RetroDECK's `bios_path` |
| `paths.sources` | `./sources`, `sources/` beside doszer, once set up the data folder's `sources` (`~/.local/share/doszer/sources`, `%USERPROFILE%\doszer\sources`); until then, a temporary folder |
| `paths.saves` | `./saves`, `saves/` beside doszer, for `run` RetroDECK's `saves_path/<folder>` for an archive under its `roms_path`, doszer's cache - once set up (a config file exists); until then, a temporary folder per game, deleted after it |

`doszer env` and `doszer config` show which applies, and where it came
from.

### Portable

A `config.toml` beside the executable makes doszer portable: it is the
user config file, `system/`, `saves/` and `roms/` beside the executable
are the default directories, and `state/` holds play time, the window's
state and the logs. `doszer env portable [DIR]` sets
this up in DIR (default: doszer's own directory): a copy of the
executable, the three folders, and a commented `config.toml` carrying
the current settings except the directories. `--copy` also copies, from
the directories in effect, the shells and OS images (and sound fonts and
MT-32 ROMs) of the system directory, every `.dosz` under the ROM
directories with the parent archives they need, and those archives'
saves; `--from FILE` takes the settings
and directories from FILE instead (and implies `--copy`). A file already
there with the same size is skipped, so running it again copies only
what's new. Other systems' BIOS files and ROMs are left behind.

`doszer config` lists every setting with its value and source (a file,
or `default` and the default's own source). Keys are dotted:
`paths.system`, `build.ogg_quality`. `config set KEY VALUE...` and
`config unset KEY` edit the user config file (`--file` another one),
keeping its other lines and comments; only `paths.roms` takes several
values. A relative path is taken from the working directory and stored
relative to the file when it lies under the file's directory. Table
entries are `install.os.NAME` and `install.templates.NAME`. `config init [FILE]` writes a commented file listing
every setting (`-` for standard output); `--current` writes the settings
the config files set now instead of only defaults.

`install.os` and `install.templates` merge by key across layers; every other setting is replaced
whole by the most specific layer that sets it. `repack` has no source
directory, so it skips the `[x-doszer]` layer.

## Install

`install` runs an installer under DOSBox Pure (see "DOSBox Pure in
doszer") and extracts what it wrote into the source. It packs the source (install media included,
`DOSZ.TOML` and `DOSBOX.BAT` left out) into a temporary archive with a
unique name, so the session's save files are fresh, starts DOSBox Pure on
it, and waits for its window to close. Then it reads the save files:

| Boot model | Session starts | Install to | Changes read from |
|---|---|---|---|
| OS image | the OS image (`boot.os`) | D: | `<name>-<HASH>.sav` over the D: disk DOSBox Pure builds from the archive |
| Shell | the shell (`boot.shell`) | C: | `<name>.pure.zip` |
| Plain | DOSBox Pure's start menu | C: | `<name>.pure.zip` |

An OS image session runs under "Save Difference Per Content", so the OS
image is never modified and C: changes land in `<name>-CDRIVE.sav`;
they're listed, not extracted, since every archive shares C:. (Archives
themselves run under "Discard", specification §12; `install` keeps C:
for its one session so `--drive c` can read it.)

The OS image must be a raw `.img` or a fixed-size VHD, not a dynamic
(growing) VHD: DOSBox Pure's "Save Difference" mode compares written
sectors against the wrong bytes of a dynamic VHD and silently drops some
writes, corrupting the session's C: (and, in a frontend, any game's C:
changes). `install` refuses a dynamic VHD; "Discard", which `run` uses,
is unaffected. To convert one:
`qemu-img convert -O vpc -o subformat=fixed dynamic.vhd fixed.vhd`.

An OS image session boots `boot.os`, the image the game runs on; a
prepared image (`prepare os`) starts Program Manager, which runs
installers. `install.os`, unset by default, maps `boot.os` to another
image to install with instead (e.g. the unprepared original, for an
installer that needs Explorer as the shell), and `--os` overrides both.
A session that changed no file on D: (Windows may still leave
an empty D: save) but added a folder outside `WINDOWS` on C: is read from
C: (an installer that only works in its default folder there, common
under Windows 9x), and says so; `--drive c` or `--drive d` insists on one; the folder is `--dir`, or the one
top-level folder outside `WINDOWS` every change is under. The game's paths
then name C:, which the manifest's `[[layout.rewrite]]` rules can fix
(`build --dry-run` suggests rules for paths that move).

The folder to extract is `--dir`, or else chosen from the top-level
folders the changes are in: the only one, also when files in the root
changed beside it (a launcher batch file the installer wrote there,
listed as not extracted); of several, the only one named like the game
(`HOCUS` of Hocus Pocus, `DESCENT2` of Descent II), else the one holding
at least 80% of their bytes (a sound driver or utilities folder beside
the game is small); with no folder, the root (`--dir /` asks for it).
When no folder stands out, `install` lists them with their sizes, keeps
the session's save (and, for D:, the session's content) and prints the
`install --from` command that extracts one without installing again;
the window offers the folders to choose from. A session that changed nothing extracts nothing:
DOSBox Pure doesn't save a file rewritten with the same content, so
running a setup program and keeping its settings leaves no change. A
game that comes installed doesn't need `install`; `init` and `build` it
as it is. Other changes are listed. A file already in the source
with different content stops the extraction unless `--force` is given.
Paths match the source's case-insensitively, as DOS paths do: a changed
`GAME/SETUP.CFG` replaces the source's `game/setup.cfg`. Save files are removed after a successful extraction unless `--keep` is
given.

For a plain model install, `install` lists the `.BAT`, `.COM` and `.EXE`
files the installer added in the extracted folder or one folder below it,
and if the manifest has no `exec`, sets it to the program that stands out
by `init`'s rule (not under `--dry-run`, which only lists the programs). Under the other models the shell or OS image starts the
game (`WINDOWS.BAT`), so there is no `exec` to set.

Installers for Windows 95 and 98 often record settings in the registry,
on C:, which the archive boots as it was, without them. So whenever C:
changes are read from a Windows 9x OS image (an OS image session, or
`--from` a `-CDRIVE.sav` or an image with a template), `install` compares
its registry (`WINDOWS\SYSTEM.DAT`, `WINDOWS\USER.DAT`) before and after,
and writes what the installer added for its program as `INSTALL.REG` in
the extracted folder: keys under `Software`, except the ones Windows
changes on its own (`Microsoft`, `Classes`, `Description`). It prints the
line `WINDOWS.BAT` needs to restore them at each startup:

```bat
REGEDIT /S D:\GAME\INSTALL.REG
```

A game that reads nothing from the registry runs without it.

The extracted folder is on D: in the archive wherever the game was
installed, so with `--drive c`, paths into it in `INSTALL.REG` are moved
from C: to D:.

Installers also put runtime DLLs into Windows' own folders
(`C:\WINDOWS\SYSTEM`), which the archive doesn't carry either. So
`install` reads the import tables of the extracted folder's programs and
copies each DLL the installer added to or changed in `C:\WINDOWS` or
`C:\WINDOWS\SYSTEM` that one of them imports (and the DLLs those import)
beside the program: Windows looks in a program's own folder first. Other
changes to Windows, such as fonts, are listed but not carried over.

`install --from <file>` skips DOSBox Pure and extracts from an existing
save or disk image:

| `--from` | Also needs |
|---|---|
| `<content>-<HASH>.sav` (D:) | `--content`, the archive it was made over; the hash must match |
| `<content>-CDRIVE.sav` (C:) | the image it was made over: `--os`, `install.os` or `boot.os` |
| `.pure.zip` | (`--content` to tell modified files from added ones) |
| `.vhd`, `.img` | `--template` or a configured template to compare against, else `--dir` |

Limitations: a change is detected by size or modification time; the
content must not have a `<content>.pure.zip` of its own layered over it,
or parent archives.

## Start

`doszer start SOURCE` lists the programs installed in a source (not on
its discs), helpers such as setup and uninstall programs aside, the
likeliest first (the one `init` would pick): DOS programs under
the plain model, each by the batch file that starts it if the game has
one; Windows programs too under the shell and OS image models.

`doszer start SOURCE PROGRAM` makes the game start with PROGRAM (a path
in the source):

- plain model: `boot.exec`, its 8.3 DOS path on C:;
- shell model: a `WINDOWS.BAT` in the source's root that starts Windows
  with RunExit and the program (README "Preparing a shell"), 8.3 paths;
- OS image model: a `WINDOWS.BAT` (specification §12) that changes to the
  program's folder on D: and `START /W`s it, long names quoted; an
  `INSTALL.REG` in the program's folder or one above it (from `install`)
  is restored first with `REGEDIT /S`; `--display 640x480x8` first
  switches Windows 98 to that mode (QuickRes: `RUNDLL
  DESKCP16.DLL,QUICKRES_RUNDLLENTRY`, no restart), for a game that
  wants 256 colours.

An existing `WINDOWS.BAT` is replaced only with `-f`; `-n` shows the
change. The window's Build > Import a disc runs it after `install`.

## Run

`doszer run FILE.dosz` plays a built archive, to try it without a
frontend. Its saves are named after the archive in the save directory, so
the next `run` continues from them. An archive that boots an OS image
runs under "Discard" (specification §12): the image is never written to,
C: starts from the image every time, and only the archive's own D:
changes are kept.

`--option KEY=VALUE` sets a DOSBox Pure core option for the session, e.g.
`--option cycles=max` or `--option midi=mt32` (the `dosbox_pure_` prefix
is optional; keys are in DOSBox Pure's `core_options.h`). Specification
§12's options can't be changed.

`doszer FILE.dosz`, with no command, does the same, so doszer can be the
program that opens `.dosz` files (`doszer "%1"` on Windows). Any other
file or a folder (`doszer FILE`, `doszer gui FILE...`) opens in the
window, as if dropped on it. Opened from
Explorer, it closes the console Windows gives it, and shows an error in a
message box instead.

`doszer associate` (Windows) registers doszer for the current user as
the program that opens `.dosz` files, with doszer's icon
(`HKCU\Software\Classes`, no administrator rights; `-n` shows the keys,
`--remove` takes them out again). A program picked in Explorer's "Open
with" still takes precedence. Explorer shows the one doszer icon for
every archive: an archive's own `DOSZ.ICO` would need a shell extension
DLL, which doszer doesn't ship.

## Parents

An archive that only holds files games share - a shell, a common
library, like a Windows 3.x games pack the games sit on - is a parent
(specification §5.3), named `.dosp` so frontends listing `.dosz` don't
offer it as a game; doszer's window lists them on their own page.
`doszer convert FILE` renames an archive to `.dosp` (`--to dosz` back)
and re-points the archives beside it that use it, adding a minimal
manifest to one built without doszer. Converting to `.dosp` removes
`WINDOWS.BAT`, which would start its program in every child without one
of its own.

`doszer child PARENT` lists the programs in a parent; `doszer child
PARENT PROGRAM` builds a game over it, beside it, that starts PROGRAM:
its manifest names the parent and boots what the parent boots, with a
`WINDOWS.BAT` starting the program under a shell or OS image (as
`start` writes it) or `boot.exec` under DOS, and the program's icon.
`--name` names it (default: the program's file name). The window's
Parents page offers it as Create child.

A games pack on a floppy, for example: Build > Import a disc with the
floppy image (Windows 3.x, Install first: its setup runs from A:), then
Convert to parent, then Create child for each game.

## Dependencies

`doszer deps FILE...` shows what an archive needs to run, as DOSBox Pure
resolves it: its parent markers, archive by archive (each looked up
beside the one naming it), and the shell or OS image the `AUTOBOOT.DBP`
in effect boots - the nearest archive's, since the chain is merged into
one C: with a child's files winning - found in the system directory or
not:

```
SkiFree.dosz
└─ BOWEP.shell (parent; AUTOBOOT.DBP S*dosbox_pure/Win31, in effect)
   └─ dosbox_pure/Win31 (shell: /path/to/system/dosbox_pure/Win31.dosz)
```

A missing parent, a loop, two parent markers or a missing shell or image
is reported, and the command exits 1. `--used-by` also lists the
archives beside FILE that have it as a parent, at any remove: what a
shared shell archive is holding up. The Games page shows the same, from
a game's right-click menu.

## Logs

Once doszer is set up (a config file exists), every command that makes
or changes something - `dump`, `init`, `build`, `install`, `start` and
`child` given a program, `repack`, `convert`, `set`, `prepare`,
`export` - records its run under `logs/` in doszer's state directory
(see [First run](#first-run)). Runs are kept by session: the commands
one of the window's flows ran, or a command run on its own, a session
of one. A session's folder is named by when it started, so the folders
sort by date; in it, an index and a folder per run, numbered in the
order they ran (a session can run a command twice: two discs, an
install again):

```
logs/
  20261127-123432.519/
    session.json        the game, its source and archive, the result, the runs
    01-dump/            report.json, transcript.log, redumper.log
    02-init/            report.json, transcript.log, DOSZ.TOML.after
    03-install/
    04-start/
    05-build/
```

A run is named by its session and folder (`20261127-123432.519/05-build`),
a session by its folder's name. A run's folder holds:

- `report.json`: the command line and working directory, doszer's,
  DOSBox Pure's and redumper's versions, every setting in effect and
  where it came from, each step with its timing, the choices doszer made
  itself and why, warnings, and the result (`ok`, `failed` with the
  error, or `interrupted`).
  Per command, what it did:
  - build, repack (and the archive set, convert or child wrote): the
    files collected, what trim, flatten and rewrite changed, disc images
    converted, each declared disc with its Redump name, track hashes and
    the image that matched, and the archive written - its size, SHA-1 and
    CRC-32, and every entry's size, compressed size and method;
  - install: every file the installer added, changed or deleted, what
    was extracted, and the folder chosen and why;
  - dump: the tracks' hashes in Redump's layout, the Redump disc they
    match (or the closest) and the datfile used.
- `transcript.log`: everything the command printed, a timestamped line
  each (`out`, `err`), with its steps (`step`), choices (`why`) and
  detail the terminal doesn't show (`log`).
- Files as the run found them and left them: the source's `DOSZ.TOML`
  and `WINDOWS.BAT` (`.before`, and `.after` if the run changed them),
  the manifest embedded in the archive written (`DOSZ.TOML.archive`),
  and redumper's log (`redumper.log`).

A dry run (`-n`) isn't recorded; `--no-log` skips one run.

`doszer logs` lists the runs, newest first. Given a run's ID it shows
that run's report; given a session, or a source directory or archive,
it lists that game's history: every run linked to it through a shared
source, archive or session, along the chain (the source's build, that
archive's repack, the repack's `set`). `--transcript` prints the runs'
output instead.

`doszer logs --delete RUN|SESSION|PATH...` deletes runs' logs (never
the archives they built).

`doszer logs --export FILE.zip [RUN|SESSION|PATH...]` packs runs - by
default the last run's history - into one ZIP for debugging:
`commands.txt` (their command lines in order, with the working directory
and, as comments, each run's time, result and the choices doszer made,
to replay them), each session's index and run folders under `runs/`, as
they are in `logs/`, and this machine's
`env.json` and `settings.json`. Game data never goes in: files are listed
by name, size and hash only. Everything is redacted unless `--no-redact`:
the home folder becomes `~`, any user's folder in a path (`C:\Users\x`,
`/mnt/c/Users/x`, `/home/x`) `<user>`, and the user and host names, as
words, `<user>` and `<host>`. The window's
commands are recorded the same way, as the command lines they run; one
flow's runs (Import a disc: dump, init, install, start, build) share a
session, so they are listed together.

## Window

`doszer gui` opens doszer's window; `doszer` with no arguments opens it
too when started without a terminal (from Explorer, a shortcut or a
desktop menu). It works the same on Windows and Linux. The menu bar holds every
action:

| Menu | |
|---|---|
| File | Open (an archive, to play), Export all games (to RetroDECK), Quit |
| View | List or grid, sort, refresh |
| Build | Import a disc, Build a folder, Repack an archive, Prepare a shell or OS image |
| Tools | Settings, Verify and Lint (an archive, or all games), Environment |
| Help | Keyboard shortcuts, Credits (doszer and what it embeds, linked), About (right-click the icon to save it) |

The game folders, the system directory and the logs are read again
when the window regains focus and when a tab is clicked, as well as by
View > Refresh.

A file dropped on the window plays (a `.dosz` with a valid manifest),
starts an import (a disc image: `.cue`, `.iso`, a `.zip` of one; a
floppy image; a game's `.zip`) or a build (a folder); a `.zip` holding a
valid manifest is repacked into the ROM folder. A `.dosz` without a
valid manifest says what it has instead - no manifest, one that isn't
valid, an old one (its format) - and offers to import it, to come out
with a valid one, or to play it as it is. A message cut short in the status bar
shows whole when clicked. Below the menu bar, three tabs
(Ctrl+1 to Ctrl+3), the page shown last coming back next time:
Dashboard, Library - its Games, Parents, Systems, Sources and Saves
views - and Logs.

- **Dashboard** (the first page on a first run): the totals (games,
  parents, systems, size, play time), each opening its page; the
  problems (unreadable, broken parent chain, system not found, Windows
  too old - its programs need a newer Windows than any shell or image
  here - and no icon), each with its count, opening the games it applies
  to, and the builds whose last run failed, opening its log; the games
  played most recently, each opening the game; those built most
  recently, from the logs (failed builds too), each opening its run in
  Logs - without logs, the archives' dates, opening the game; and what
  the games run on, each opening those games.

- **Library > Games**: every `.dosz` under the ROM directory, at any depth, as a
  list or grid: each archive's icon (`DOSZ.ICO`, else its initial),
  name, folder, how it boots (DOS, a Windows 3.x shell, an OS image,
  flagged when the system folder lacks it), when it was last played,
  for how long, and its size. On the right, the oldest Windows its
  programs need ("Windows 95", from their headers, as `init` and `info`
  read them; a parent's when the game has none of its own), in red when
  no shell or image in the system folder is new enough or the one it
  boots is too old (judged by their names, e.g. "Windows 98 (games)"),
  and its disc: the first data track's SHA-1 from its manifest, short
  (a click copies it whole), marked Redump when Redump has every disc the
game declares; else, or with no disc at all, a muted Unverified: no
  datfile doszer reads vouches for it (Redump covers discs only). The
  System menu's Unverified shows those games. A
  game over parent archives shows its
  chain, and one whose chain is broken says why. The System menu shows
  only the games booting one system (DOS, a shell, an OS image), needing
  one, missing their system, or with a broken chain; Tools verifies every game
  (`doszer verify --all`). Typing filters by name, folder or system
  (Esc clears); arrows, Page Up/Down, Home and End move; Enter or a
  double click plays the game with `doszer run` in its own process, one
  at a time.
- **Library > Parents**: every `.dosp` under the ROM directory: icon, name,
  folder, what it boots and the games beside it that use it. Its menu
  shows dependencies, verifies, lints, creates a child (`doszer child`), or converts it back to a game (`doszer
  convert --to dosz`); a game's Tools > Convert to parent does the
  reverse.
- **Library > Systems**: the OS images and shells in the system directory, with
  their kind (fixed or dynamic VHD, raw image, shell), size, which is
  the default, and which games boot each; and the ones games boot that
  the folder hasn't. The selected one can be made the default, or
  prepared: `doszer prepare` makes a game-ready copy beside it, under a
  name you choose, the original untouched.
- **Library > Sources**: the folders in `paths.sources` - games dumped,
  imported or installed, before they're built - with their size, and
  what the logs say of them: built (and into which archive), last build
  failed, or not built (a leftover). Its menu opens the folder, its
  build log or the game, or deletes it; the archive stays.
- **Library > Saves**: the DOSBox Pure saves the games keep (C: changes,
  an OS image's C: and D: changes), each with its game - or "no game",
  when its archive is gone - size and date; a game's menu > Saves shows
  only its own. Its menu shows the game or the file, or deletes it.
  Deleting a game offers to delete its saves too (unticked: they're
  progress) and the source folder the logs say it was built from
  (ticked); deleting runs in Logs offers their source folders
  (unticked). A run's report has a Source button when its source folder
  is still there.
- **Logs**: the recorded runs (see [Logs](#logs)), newest first, one
  item per session - the commands one flow ran, e.g. Import a disc's
  dump, init, install, start and build, with its result and the time
  its commands took - or per run outside one. An item opens into its
  runs (a click on the selected item, or Enter, Right and Left). A
  session's summary lists its commands, each opening its report, what
  was chosen, the warnings and the archive it ended with. A run's
  report:
  its command line, steps and their timings, the choices doszer made,
  warnings, the discs and their Redump match, what install changed, the
  archive written, the game's history (every linked run, each opening
  its own), the attached files, and the archive's entries, the largest
  first, with their sizes, compression ratio and method. Transcript
  shows its output (`doszer logs --transcript`); Export packs its
  history into a ZIP in a folder you pick (`doszer logs --export`,
  redacted).

Tools > Settings (Ctrl+,) is a dialog:

- the folders (typed, or picked with Browse: Windows'
  folder browser, zenity or kdialog on Linux), the default OS image and
  shell, Ogg quality and the Redump datfile; Save writes the changes to
  the config file, keeping its comments; empty fields fall back to the
  defaults, shown greyed in them.

On Windows the menu bar is the window's title bar: doszer's icon (its
version when hovered), the menus, the game running, and the window's
buttons; drag the bar's empty part to move the window, double-click it to
maximize, and drag the edges to resize. Elsewhere the window manager's
title bar stays.

A right click on a game opens its menu, submenus cascading: Play, Play
fresh (`run --fresh`: no saves read or kept, as a new player starts it), Info
(what `doszer info` reports, laid out: the icon, the archive, what it
runs on, each disc with its SHA-1 and Redump match, linking the disc's
Redump page; MobyGames, PCGamingWiki and IGDB searches for the game's
name), Edit, Gamepad,
Saves, Tools (Dependencies, Verify, Lint, Build log - its newest run in
Logs, when one was recorded -, Repack, Export, Convert to parent, Advanced:
edit WINDOWS.BAT or DOSZ.TOML as text), Change (Parent - the `.dosp`
files beside it -, and Boots: DOS, each shell and each OS image, the
current one marked; one of the game's own model is swapped in at once,
one of another opens Edit on it for the program it starts; those the
game's programs need a newer Windows than are greyed, as is DOS for a
Windows-only game), Show in folder, Delete. A submenu with no room on the right opens on the left.
A parent's menu also exports the games using it; a shell's or OS
image's exports the games booting it, prepares it, or deletes it.
Every action but Info is the doszer command that does it, run in its own process
and shown in a dialog with its command line and live output - the
command line can do anything the window does. Saving Edit or Gamepad is
the exception: its repack runs in the background, the status bar showing
it, and its dialog opens only if it fails; saves to one archive run one
after another, and its editors open again once they're done. Repack and the changes ask
first.

Lists select several items, as file managers do: Ctrl+click adds or
removes one, Shift+click takes the range from the last one clicked, and
a drag from an item takes the items it crosses (Ctrl+A in Logs takes
them all). A right click on the selection opens its menu: games export
(each with what it needs: its parents, shell or OS image), verify or
delete; parents and system files export the games using them or delete;
Logs' runs export into one ZIP or delete (Delete key). Deleting asks
first, says which games it leaves unable to start, and is for good: the
files aren't moved to the trash.

Edit opens a game's settings: a form over its embedded manifest (name;
boots DOS, Windows 3.x or Windows 9x, with the program, shell or OS
image; for Windows, the program WINDOWS.BAT starts and 256 colours, as
`doszer start` writes them; parent; icon, from the archive's ICO files
and programs, or a file added with `repack --add`). Save checks the manifest and runs `doszer repack --manifest`;
WINDOWS.BAT goes into the manifest as a `[[file]]`, so every later
build keeps it. AUTOBOOT.DBP, PADMAP.DBP and DOS.YML aren't edited
directly: they're generated from the manifest's `[boot]` and
`[[input.pad]]`. `doszer manifest FILE.dosz` prints an archive's
manifest, for the same edit on the command line.

Help > Keyboard shortcuts lists the keys. Text to read - dialogs'
messages and build output, Logs' reports - is selectable by character:
drag over it, or double-click a word, triple-click a line, then Ctrl+C
or right-click > Copy (Copy all takes the whole report). A line wrapped
to fit pastes as one line, and a label and its value a tab apart. What
is clicked - buttons, list items, links - isn't selectable. Tables (Keyboard
shortcuts, Credits, About) select whole rows. Build dialogs' Copy copies
their whole output.

### Building games

Build > Import a disc (Ctrl+N) makes an archive from a disc, into a ROM
folder, by the commands one would type:

1. **Where is it?** A CD drive (listed with its disc's label on Windows;
   the number of discs, asked for in turn), or disc image files: a CUE
   sheet with its BIN files, or a zip of one, per disc - several chosen
   at once, or dropped on the window, are one game's discs, in name
   order (Disc 1, Disc 2, ... Disc 10), built into a single archive.
2. **How should it be built?** Name; OS (Auto, from its programs and
   the system folder, or DOS, Windows 3.x, Windows 9x); CD audio, Ogg
   Vorbis (needs ffmpeg; WAV is the default without it) or WAV; ROM
   folder (or a system subfolder, e.g. RetroDECK's `windows9x`); and
   whether to keep the source files (the dump and DOSZ.TOML).
   And whether to install it first (on by default).
3. **Build**: `doszer dump` (or `dump --from FILE`, once per disc) into
   `paths.sources/<name>` and `doszer init`, one after the other in a
   dialog with their output. Installing, it then says what comes next and
   runs `doszer install`: DOSBox Pure opens with the disc, you run its
   setup and close the window, and the installed files are extracted
   into the source; install's report stays up until Next. A last page lists the programs the setup installed
   (`doszer start SOURCE`), the likeliest chosen, and Build runs `doszer
   start SOURCE PROGRAM` (`boot.exec`, or a `WINDOWS.BAT` for Windows)
   and `doszer build`. The new archive is selected in the list. The dump (BIN/CUE and DOSZ.TOML) stays in `paths.sources`
   to rebuild or change later, unless not kept. Until doszer is set up
   it goes to a temporary folder instead, removed afterwards.

A game built without installing boots DOSBox Pure's start menu (or
Windows), from which it runs off its disc.

Build > Build a folder (Ctrl+B) does the same for files already on disk
(a game someone installed, a disc's files), built where they are: `doszer
init` only if the folder has no `DOSZ.TOML`, an optional install, then
`doszer build` into a ROM folder, as a game (`.dosz`) or a parent
(`.dosp`). Repack an archive and Prepare a shell
or OS image run `doszer repack` (in place) and `doszer prepare`.

### First run

With no config file, the window asks where doszer should keep its
settings, saves and play time:

- **Portable**: everything beside doszer (`config.toml`, `roms/`,
  `system/`, `saves/`), as `doszer env portable` sets up. Not offered
  where doszer's folder can't be written to.
- **User profile**: the user config file (`~/.config/doszer/config.toml`,
  `%APPDATA%\doszer\config.toml` on Windows), with `roms`, `system` and
  `saves` folders in `~/.local/share/doszer` (`%USERPROFILE%\doszer` on
  Windows) - or RetroDECK's folders, when RetroDECK is installed.
- **Don't save**: nothing is written, and the question comes back next
  time.

Until doszer is set up, it writes nothing of its own: `run` keeps a
game's saves in a temporary folder deleted when the game closes, and
the window keeps play time for the session only. (Caches - the
extracted DOSBox Pure core, Redump's datfile - are not settings or
saves, and are kept.)

Play time is kept in `playtime.json`, the window's size and view in
`window.json` and run logs in `logs/` (see [Logs](#logs)), all in doszer's
state folder: `state/` beside doszer when portable, else `$XDG_STATE_HOME/doszer` (default
`~/.local/state/doszer`) on Linux and `%LOCALAPPDATA%\doszer` on
Windows. Archives under the ROM directory are recorded by their path
inside it, so moving the whole folder (or a portable doszer to another
drive) keeps their history.

## DOSBox Pure in doszer

`install` and `run` use the DOSBox Pure libretro core doszer embeds,
built from DOSBox Pure 1.0 Preview 8 (`make core`), which doszer's
save-file handling was checked against, in a window of their own. The
core is unpacked to the user cache directory on first use. doszer passes
the core its options directly, so no frontend's configuration is read or
changed.

- OS images and shells come from `paths.system` (`--system-dir`), else a
  `system/` folder in the working directory, else one beside the doszer
  executable (as standalone DOSBox Pure keeps its own), else RetroDECK's
  BIOS folder (`bios_path` in
  `~/.var/app/net.retrodeck.retrodeck/config/retrodeck/retrodeck.json`).
  A manifest's `os = 'dosbox_pure/Win98'` is then
  `system/dosbox_pure/Win98.vhd` (or `.img`).
- `run`'s saves go to `paths.saves` (`--save-dir`), else a `saves/` folder
  in the working directory, else one beside the doszer executable, else,
  for an archive in RetroDECK's ROM folders (`roms_path`), RetroDECK's own:
  `<saves_path>/<the archive's folder>`, as RetroArch sorts saves by
  content directory (`roms/dos/Game.dosz` saves in `saves/dos`,
  `roms/windows9x/Game.dosz` in `saves/windows9x`), so `run` and RetroDECK
  continue each other's games. Otherwise, and always for `install`, whose
  session saves are throwaway, `paths.saves` or `doszer/saves` in the user
  cache directory.

#### Controllers

Game controllers work in `doszer run` and `install`: the first connected
is port 1, the next port 2, and so on, plugged in before or during the
game. Each is DOSBox Pure's RetroPad, so the archive's `[[input.pad]]`
mapping, DOSBox Pure's built-in ones and its Controller Mapper (L3, by
default, opens its menu) all apply as in RetroArch. Buttons go by
position: the bottom face button is the RetroPad's B, whatever the
controller prints on it. In the window's gamepad editor, pressing a
button, a trigger or a stick picks that control, held ones light up,
the stick caps follow the sticks and the triggers fill as they're
pulled.

#### Hotkeys

| Keys | |
|---|---|
| Click | capture the mouse (the desktop cursor hides) |
| Ctrl+F10 | release the mouse |
| Alt+Pause | pause and resume (releases the mouse; the title says "paused") |
| Alt+Enter | toggle fullscreen |
| Alt+F12 (hold) | fast-forward, without sound |
| Ctrl+F5 | screenshot, at the game's resolution, to `Pictures/doszer` in the home directory |
| Ctrl+F4 | next disc: the next disc or floppy image in the drive, named in the title |

Pause, fast-forward, screenshot, disc swap and mouse release use DOSBox's own keys.
On a Steam Deck (or any Steam Input controller), they can go on a Steam
menu or the back buttons, as key presses. A game's own rarely used keys
are better in the archive, as DOSBox Pure's action wheel (`[[input.pad]]`
`wheel`, spec §5.9): it then works the same in RetroArch, `doszer run`
and on any controller. Under WSLg the desktop pointer stays visible over
the window, as WSLg draws it on the Windows side; use the Windows build
there. It's built
for linux/amd64 and linux/arm64 (glibc 2.28 or later and the system's
SDL2; WSLg under WSL) and windows/amd64 (it carries SDL2).

## Frontend setup

Archives assume these DOSBox Pure core options (see the specification, §12):

| Option | Value |
|---|---|
| `dosbox_pure_bootos_ramdisk` | `true` (Discard) |
| `dosbox_pure_menu_time` | `0` |

OS images and system shells go in a `dosbox_pure/` subdirectory of the
frontend's system directory, e.g. `dosbox_pure/<image>.vhd`, named
however you like: a manifest's `shell` or `os` names the file by its path
there (`dosbox_pure/<image>`), so archives that share one must use the
same name.

### Exporting to RetroDECK

`doszer export FILE...` (or `--all`, every game in the ROM directories)
copies archives into RetroDECK's folders, or a ZIP, with what they need:

- each game into `roms/<system>/`, ES-DE's system folder for how it
  boots: `dos`, `windows3x` (a Windows 3.x shell or image) or
  `windows9x` (a Windows 9x image, or one whose name doesn't tell);
- its parents beside it, where DOSBox Pure looks for them;
- the shell or OS image it boots from the system directory into `bios/`,
  at the path its `AUTOBOOT.DBP` names.

The folders are `--dir`'s (a folder holding `roms` and `bios`), else
RetroDECK's (`retrodeck.json`: its root, else its `roms` and `bios`
folders), else RetroDECK's default root (`~/retrodeck`), else the
system directory's when it is a `bios` folder beside a `roms` folder (a
synced copy). A file already
there with the same size and time is left alone; one that differs is
kept unless `--overwrite`. A shell or OS image is only ever copied when
missing, never replaced: the frontend's copy may have changed by being
played. `-n` shows the copies without making them. `--systems` limits
the export to some of `dos`, `windows3x` and `windows9x`.

`--to zip` writes the same layout into a new ZIP in `--dir` (default:
the current folder), `doszer <date>.zip` (numbered if there is one), to
unpack into a RetroDECK folder: the games and shells stored as they are
(already compressed), OS images deflated, each file keeping its time.
It never replaces a file, so it takes no `--overwrite`. `--flat` puts
every game in `roms/` itself, without a folder per system, for a
frontend other than RetroDECK; RetroDECK needs the folders, so a
RetroDECK export refuses it. Two games of one file name (from different
ROM folders, or systems under `--flat`) would land in one place, and the
export stops. ZIP over 7z: 7z
would shrink OS images about a third further (a Windows 98 VHD: 84 MB
deflated, 58 MB with xz) but games barely at all (a `.dosz` is deflated
already), and it would need an external program; every system opens a
ZIP.

The window's File > Export all games and a game's Tools > Export open a
dialog: the type (RetroDECK or ZIP), the RetroDECK root or the ZIP's
folder (the last one used, else the RetroDECK folder found), the
systems, and Overwrite for RetroDECK or Layout (a folder per system, or
one folder) for a ZIP.

### Preparing a shell

`doszer prepare shell` makes a copy of a Windows 3.x shell (a `.dosz`,
`.zip` or directory of its files) that can start a game and close
DOSBox Pure when the game quits:

```bash
doszer prepare shell Win31.dosz "Win31 (games).dosz"
```

The output is a new shell built for running games, not a copy of the
original: files Windows can do without are left out and settings are
changed, and nothing guarantees that anything else in the input is kept.
Keep the original. The changes:

- adds [RunExit](https://github.com/andshrew/RunExit) (embedded,
  MIT license) as `C:\RUNEXIT\RUNEXIT.EXE`, with its licence;
- removes swap files (`386SPART.PAR`, `WIN386.SWP`) and leftover
  temporary files (`~*.TMP`), and the permanent swap file settings in
  `SYSTEM.INI` (Windows would report the missing file at startup and
  wait);
- sets a black desktop in `WIN.INI`: no wallpaper or pattern, background
  `0 0 0`;
- lays each `--add DIR`'s files over the result, replacing files of the
  same name.

Every other file, and its date, is kept. `-n` prints the changes without
writing anything.

A game's `WINDOWS.BAT` (run instead of the shell's own `AUTOEXEC.BAT`,
so it sets `PATH` and `TEMP` itself) then starts Windows with RunExit,
which runs the game and exits Windows when it quits. The shell's startup
then ends, and DOSBox Pure closes (with `dosbox_pure_menu_time` = `0`;
`dosbox_pure_osd.h`, `PUREMENU -FINISH`). Without RunExit, as in an
unprepared shell, it starts the game in a plain Windows session:

```bat
@ECHO OFF
PATH C:\WINDOWS
SET TEMP=C:\WINDOWS\TEMP
IF NOT EXIST C:\RUNEXIT\RUNEXIT.EXE GOTO PLAIN
WIN C:\RUNEXIT\RUNEXIT.EXE /show=3 C:\GAME\GAME.EXE
GOTO END
:PLAIN
WIN C:\GAME\GAME.EXE
:END
```

`/show=3` starts the game maximized; RunExit's README lists its other
options. PRESSKEY (below) is a 32-bit Windows 95 program and doesn't run
under Windows 3.x.

### Windows 9x OS image

`doszer prepare os` makes a copy of a Windows 95/98 image with
specification §12's startup behaviour:

```bash
doszer prepare os "Windows 98.vhd" "Windows 98 (games).vhd"
```

As with a shell, the output is a new image built for running games, not
a copy of the original: keep the original. `install` can use the
prepared image (a fixed VHD, so its session's "Save Difference Per
Content" is safe): with no `D:\WINDOWS.BAT` in the source it starts
Program Manager, where File > Run, or Windows Explorer in the Tools
group, starts the installer, and an installer that adds its icons through
Program Manager finds it running. A source that already has a
`WINDOWS.BAT` runs it and shuts down instead; for an installer that needs
Explorer as the shell, map the prepared image to the original in
`install.os` (Configuration), and `install` boots the original for any
game whose `boot.os` names the prepared one. The input is a VHD (fixed or dynamic) or a raw `.img` and is
only read; the output is a fixed VHD (a raw image for raw input) of the
same size, whatever the input's type, and never the input itself. It must
be named `.vhd`, `.img` or `.ima`, the extensions DOSBox Pure lists (it
tells a VHD by its footer, not its name; `prepare shell`'s output, a
shell, must be `.dosz`). Its file
system is rebuilt in the same geometry, every file contiguous: the MBR and
boot sectors are copied unchanged, and every kept file keeps its short and
long name, attributes and dates. The changes:

- `C:\WINDOWS\SYSTEM.INI`, `[boot]`: `shell=Explorer.exe` becomes
  `shell=wscript.exe C:\WINDOWS\STARTRUN.VBS`, and `STARTRUN.VBS` (below)
  is added;
- a Program Manager group, `C:\WINDOWS\TOOLS.GRP` (Shutdown, Windows
  Explorer, Registry Editor, Control Panel, Notepad, and Notepad on
  `STARTRUN.VBS` and `SYSTEM.INI`), listed in `PROGMAN.INI`: what a
  session without a game starts;
- [PRESSKEY](https://github.com/DemiCloud/presskey) (embedded, MIT
  license) as `C:\WINDOWS\PRESSKEY.EXE`, with its licence;
- removes the Recycle Bin's contents, `WINDOWS\TEMP`'s and
  `WINDOWS\Recent`'s, the swap file (`WIN386.SWP`), `~*.TMP` files,
  `BOOTLOG.PRV`, `SCANDISK.LOG` and `FOUND.*` directories;
- lays each `--add DIR`'s files over C: (new long names get Windows-style
  `~N` short names);
- imports registry settings: a black desktop without wallpaper or pattern
  (`HKEY_CURRENT_USER\Control Panel\Colors` `Background`, `Desktop`
  `Wallpaper`, `Pattern`, `TileWallpaper`; Windows 98 ignores `WIN.INI`'s
  `[colors]`), then each `--reg FILE`, a REGEDIT4 file (no deletions).
  doszer reads the registry but doesn't write it, so Windows imports them:
  the new image is booted once, without a window, under "Keep", with a
  `WINDOWS.BAT` running `REGEDIT /S` on each file; `STARTRUN.VBS` then
  shuts Windows down, which writes `USER.DAT` and `SYSTEM.DAT`. doszer
  checks every value is there (`HKEY_CURRENT_USER` is `USER.DAT`'s
  `.DEFAULT`, so an image with user profiles fails), removes the boot's
  leftovers (swap file, temporary files) and rebuilds the image, every
  file contiguous. A few seconds on a Windows 98 image. `--no-reg` skips
  the boot and the black desktop.

It refuses an image without Windows Script Host (`WSCRIPT.EXE`) or with an
installation waiting to finish (`WINDOWS\WININIT.INI`: boot it once
first).

`STARTRUN.VBS`:

```vbs
Set fso = CreateObject("Scripting.FileSystemObject")
Set sh  = CreateObject("WScript.Shell")
If fso.FileExists("D:\WINDOWS.BAT") Then
    sh.Run "COMMAND.COM /C D:\WINDOWS.BAT >NUL", 0, True
    sh.Run "RUNDLL32.EXE SHELL32.DLL,SHExitWindowsEx 1", 0, False
Else
    sh.Run "C:\WINDOWS\PROGMAN.EXE", 1, False
End If
```

Window style `0` hides `WINDOWS.BAT`'s console window. Its output goes
to `NUL`: a hidden DOS window that has shown any output (one `ECHO`, a
command echoed without `@ECHO OFF`) stays open, finished, when the batch
file ends, so the script waiting on it never shuts Windows down and the
session never closes. An image prepared before doszer did this, or a
hand-made one running `D:\WINDOWS.BAT` directly, has that problem:
prepare it again, or keep `WINDOWS.BAT` silent (`@ECHO OFF` first, and
nothing it runs printing to the console). The fallback is
Program Manager: Explorer started by a script that isn't the configured
shell opens a folder window, not the desktop. AutoRun is Explorer's, so
with Explorer never running as the shell, discs are not AutoRun.

`install` needs a fixed VHD or raw image: DOSBox Pure loses writes to a
dynamic VHD under `diff`, which its session uses (see "Install" above to
convert one). Under "Discard" a dynamic VHD is fine.

#### Getting past a launcher

`[boot]` `input` (spec §5.3) types keys from startup, under every boot
model - DOS, a Windows 3.x shell, a Windows 9x image - written to
`DOS.YML`, so it works in RetroArch too. Waits count emulated time, and
while the keys are typed DOSBox Pure draws nothing and runs as fast as it
can, so a launcher a minute into Windows' boot is passed in seconds:

```toml
[boot]
os    = "dosbox_pure/Windows 98 (games)"
input = "(wait:45000)(enter)"             # Windows booted: press the launcher's Play
```

Characters are typed as on a US keyboard; anything else is a command in
parentheses: a key (`(enter)`, `(space)` - a space can't be typed as
itself -, `(f4)`), held and released (`(leftalt:down)(f4)(leftalt:up)`),
`(wait:MS)`, `(waitmodechange)` (the game switched video mode) and
`(delay:MS)` between keys. The keys are typed blind, so the waits must
cover the slowest boot; `input` can't be combined with `skip`. Checked
with a probe in each boot model (Notepad given text and saved, Windows
then shutting down by itself).

Windows 98 ships Windows Script Host 1.0, which has no `SendKeys`, so a
script can't press a launcher's Start button. PRESSKEY can, watching for
the launcher's window rather than waiting a fixed time: a prepared
image has it in `C:\WINDOWS`. Start it from `WINDOWS.BAT` before the game
(`%` is written `%%` there), only if it's there, so the archive still
runs on an unprepared image (the player presses the button):

```bat
IF EXIST C:\WINDOWS\PRESSKEY.EXE START C:\WINDOWS\PRESSKEY.EXE /C 104 GAME
START /W GAME.EXE
```

A game's source can carry its own helper instead, as ordinary content: a
comment in the manifest then says which release it is and where to get
it, with its SHA-256, so anyone can rebuild the source. Programs run under
DOSBox Pure's emulated CPU must not use CMOV or SSE.

## Credits

doszer exists for [DOSBox Pure](https://codeberg.org/schelling/dosbox-pure)
by Bernhard Schelling, the DOSBox-based libretro core and standalone
emulator its archives run in, and embeds a build of it for `install`. DOSBox Pure is built on
[DOSBox](https://www.dosbox.com/). Both are licensed under the GNU General
Public License, version 2 or later; their source is at those links, and
`make core` builds the embedded core from DOSBox Pure's 1.0 Preview 8
release tag. Thank you to Bernhard Schelling and the DOSBox team.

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
