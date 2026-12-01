# AGENTS.md

Guidance for AI coding agents working in this repository.

## Project

`doszer` builds `.dosz` archives for DOSBox Pure from `DOSZ.TOML` manifests.
It is the reference implementation of the DOSZ Manifest Specification in
`spec/MANIFEST.md`. Other implementations of the specification may exist; the
specification, not this code, defines the format.

## Ground rules

- **The specification is normative.** Change `spec/MANIFEST.md` first, then
  the code. Behaviour not described in the specification belongs in
  the wiki as implementation detail.
- **The README is the front page**: what doszer is (the pitch: a disc
  image in, one ROM-like file out), screenshots, a comprehensive feature
  list (one line per user-visible feature, not every option), a quick
  start, requirements, building, credits, links. Keep it current when a
  feature lands. Usage, options and how doszer decides go in
  the GitHub wiki, cloned to `.wiki/` (gitignored, its own repository;
  commit and push there). Wiki text is for technical users: explain
  doszer's logic, not what an ISO or a CLI flag is. Regenerate
  `Commands.md` with `.wiki/tools/commands.sh build/doszer` when help
  output changes.
- **Keep the specification implementation-neutral.** No `doszer` CLI flags,
  config files or workflows in `spec/`. Use RFC 2119/8174 keywords there.
- **Verify DOSBox Pure behaviour against its source**, not tutorials or
  forum posts. Cite the file and function in commit messages or comments
  where behaviour depends on it.
- **Documentation stays generic.** Use placeholders (`/path/to/system`,
  `Example Game`, `example.com`); never real user names, home paths or
  hostnames.

## Layout

```
cmd/doszer/          CLI entry point and command dispatch
internal/manifest/   DOSZ.TOML parsing, key checking, validation, init template
internal/build/      build pipeline (spec §6), archive-content validation (§11)
internal/zipw/       deterministic ZIP writer (spec §8)
internal/icon/       DOSZ.ICO (spec §6.8.4): ICO file or NE/PE icon group to ICO; ICO decoding (PNG, DIB) for the window
internal/config/     configuration layering (wiki "Configuration": [paths] roms/system/saves, [layout] (games in each ROM folder, or a subfolder per system: where builds go, what the window lists), [defaults], [build], [install.os], [install.templates]; keys dotted), portable mode, default directories (system, saves, ROMs - several) and RetroDECK's
internal/cue/        CUE parsing, track byte ranges, normalized track hash (§7.2)
internal/iso9660/    ISO 9660 reader, for [[extract]] (§5.7)
internal/padmap/     [[input.pad]] (§5.9): PADMAP.DBP and DOS.YML encoding (§6.8.2, §6.8.3); decoding PADMAP.DBP as DOSBox Pure's mapper saves it, labels from DOS.YML (doszer pad)
internal/verify/     doszer verify: an archive against its manifest and spec §8/§11
internal/export/     doszer export: archives into a Layout's folders (Layouts: retrodeck - roms/<system>, ES-DE's names, found from retrodeck.json -, plain - one roms folder; a frontend is one more entry), parents beside, shell/OS image into bios (never replaced); or that layout into a new ZIP (WriteZip); --systems filter
internal/lint/       doszer lint: quality warnings verify doesn't give (icon, identified discs, boot OS new enough, .dosp)
internal/platform/   AUTORUN.INF/program icon suggestion for init; what a program needs (MZ/NE/PE headers, NE expected and PE subsystem versions), a game's programs together (installed over disc, helpers aside, DOS versions), source scanning incl. disc images; for info and init
internal/env/        doszer env: this machine's config files, system/save directories and where they came from, shells and images (fixed/dynamic), configured names, Redump datfiles, ffmpeg
internal/info/       doszer info: an archive's hashes, boot, parents, programs by platform (MZ/NE/PE headers), compression, discs; the hashes cached in the user cache, keyed by size, mtime and central directory (cache.go)
internal/repack/     doszer repack: rebuild an archive from its own embedded manifest; doszer set: change boot settings in place (build.Refresh)
internal/prepare/    doszer prepare: game-ready copy of a Windows 3.x shell (RunExit) or Windows 9x image (STARTRUN.VBS, PRESSKEY, Program Manager .GRP writer, line-preserving INI editor; registry presets imported in one hidden boot, registry.go)
internal/vhd/        VHD reader (fixed, dynamic), for install
internal/w9xreg/     Windows 9x registry (SYSTEM.DAT/USER.DAT) reader, diff, REGEDIT4 writer and reader, for install and prepare os
internal/fat/        FAT12/16/32 reader with long names, as an io/fs.FS, for install; Tree/Write rebuild a volume in its own geometry, for prepare os
internal/vdisk/      DOSBox Pure's synthesized D: disk + .sav diffs (D: and -CDRIVE), for install
internal/install/    doszer install and run: session content, launching the built-in DOSBox Pure, directory discovery, diffing, extraction
internal/chain/      an archive's dependencies as DOSBox Pure resolves them: parent markers, the AUTOBOOT.DBP in effect (the nearest), the shell/OS image in the system directory; reverse (UsedBy); for deps, library, the window
internal/start/      doszer start: a source's start program candidates; boot.exec or a WINDOWS.BAT per boot model
internal/library/    the window's game list: .dosz archives under the ROM directory (name, boot, DOSZ.ICO), play time (playtime.json)
internal/gui/        doszer gui: the SDL-drawn window, three tabs: Dashboard (dashboard.go: totals, problems incl. failed builds, recent games, recent builds from the logs, what they run on; each a link), Library - Games (list/grid, search, sort; games run as `doszer run` child processes), Parents (parents.go), Systems, Sources and Saves (storage.go: library.Sources/Saves, matched to builds through the logs and to games through install.GameSaveDir) -, Logs (logs.go: runs, the selected one's report and history, Transcript/Export as `doszer logs`; one session ID per flow, runlog.SessionEnv), Export (export.go), the Settings dialog, the first-run dialog, the menu bar (menubar.go: File, View, Build, Tools, Help; drag and drop; on Windows also the title bar, titlebar.go: a borderless window, the icon - name and version on hover -, the game running, the window buttons on their own layer, SDL's hit test for dragging and resizing), Gamepad (padeditor.go: [[input.pad]] on a drawn controller, a port at a time, the action wheel, From save; saved by repack --manifest), Edit (editor.go: a form over the manifest, WINDOWS.BAT and DOSZ.TOML in textarea.go, saved by repack --manifest), Build > Import a disc and Build a folder (addgame.go: dump/dump --from, init, install, start, build as step runs); widgets.go (fields, buttons, dropdowns, layers); os_*.go (Explorer/xdg-open, folder picker); TestScreenshot renders every page to PNGs (also as the Windows test binary through WSL interop)
internal/libretro/   built-in frontend: hosts a libretro core in-process (environment, directory-only VFS, SDL window/input/audio, the status bar: status.go)
internal/sdl/        the few SDL2 functions internal/libretro uses, loaded at run time through purego
internal/gamepad/    game controllers through SDL's GameController API, positional (A = RetroPad B = [[input.pad]] b): the player's RetroPad per port, the gamepad editor's press-to-pick and live view
internal/dl/         dlopen/LoadLibrary without cgo
internal/builtin/    programs embedded at build time, extracted to the user cache: the DOSBox Pure core (and SDL DLLs on Windows, `make core`), redumper (`make redumper`); guest programs, the same on every platform: RunExit, PRESSKEY (`make guest`)
internal/flow/       the commands that make an archive (dump/import, init, install, extract, start, build, repack), planned once for doszer make and the window's Import a disc / Build a folder
internal/dump/       doszer dump: a CD to BIN/CUE with redumper (Windows redumper through interop under WSL), resumable; a floppy drive to an image (--floppy, floppy.go: the raw device, bad sectors retried then zeroed); or --from an existing image (Import; .cue, .iso, a zip of one), a floppy image (an ImageDisk .imd converted to .img, imd.go), or a game's archive (ImportArchive: a zip of its files, a .dosz without a valid manifest)
internal/redump/     Redump datfile: load (Logiqx XML/zip, compact), embedded snapshot (`make dat`), cached run-time copy, track matching; any CUE image (or zip of one) read in Redump's track layout, read-offset correction; Mode 1 and Mode 2 Form 1 sector rebuild (EDC/ECC, sector.go; XA subheaders predicted from the ISO 9660 file system, xa.go) so an archive's ISO tracks hash as Redump's raw ones, both ways in one read (ArchiveImages, for redump and verify)
internal/interrupt/  removes registered temporary paths on SIGINT/SIGTERM, then runs exit hooks (a run log's last write)
internal/wikidata/   a Wikidata snapshot (CC0, `make wikidata`, gitignored like Redump's): DOS/early Windows games' MobyGames, PCGamingWiki, IGDB IDs, looked up by title for init's [ids]
internal/puredos/    Pure DOS DAT (github.com/PureDOS/DAT): Logiqx datfiles of installed DOS games, fetched at run time into the user cache (weekly, never built in: no stated terms); an archive without a disc matched by file name, size and CRC-32 from its central directory, for info, the library and Info
internal/redact/     removes home folders, user and host names from what is shared (the logs ZIP): one list of rules, applied to text and JSON values
internal/runlog/     run logs under config.LogsDir: a folder per session (named by its start time: the window's flow, or one command), session.json indexing it, a numbered folder per run (01-dump: report.json, transcript.log, attachments); Stdout/Stderr, which cmd/doszer prints through, tee into the transcript; status steps and Decide's choices recorded; List/Find/History (runs linked by session, source or archive, along the chain) for logs and the window; Export (the debug ZIP: commands.txt, runs/, redacted)
internal/status/     terminal progress: current step with a spinner, finished steps (SetHook: their timings, shown or not)
internal/output/     --format (romctl's names): fancy/plain text, or a result as JSON/YAML/TOML/CSV
assets/              the icon (doszer.svg; doszer-small.svg for 16/24 px), its .ico; `make icon` renders it into cmd/doszer's .syso and internal/libretro/icon.png; screenshots/ for the README (internal/gui's TestScreenshot: dashboard, list as library, info, padedit as gamepad, DOSZER_GUI_GAME="Betrayal in Antara")
examples/            complete example manifests (checked by internal/manifest's TestExamples)
Makefile             build/test/vet/install/release (see `make help`)
spec/MANIFEST.md     The specification (normative)
README.md            overview, quick start, building, credits; links to the wiki (.wiki/)
```


## Conventions

- Go 1.24+. Code MUST pass `gofmt`, `go vet` and `go test ./...` (`make vet`,
  `make test`); `make build` for a local binary, `make help` for every
  target.
- Standard library first. Add a dependency when it's needed and the
  simplest good solution, not to save a little code; no unneeded
  dependencies. Current: `github.com/pelletier/go-toml/v2`,
  `github.com/spf13/pflag` (GNU-style options, the same library the
  sibling `romctl` uses through cobra - five commands don't need cobra),
  `golang.org/x/image` (the window's text: the opentype rasterizer and
  the Go fonts, BSD; v0.36.0, the last needing only Go 1.24, which
  brings `golang.org/x/text` for `sfnt`'s legacy cmaps),
  `github.com/ebitengine/purego` (loading the DOSBox Pure core and SDL2
  without cgo, so every release target still cross-compiles with
  `CGO_ENABLED=0`; v0.10.0, the last needing only Go 1.18 - v0.11 needs
  Go 1.25), `go.yaml.in/yaml/v3` (`--format yaml`; the YAML
  organization's maintained continuation of `gopkg.in/yaml.v3`, which
  `romctl` still uses).
- The built-in frontend embeds DOSBox Pure, built from a pinned release
  (`make core`, `DBP_REF` in the Makefile; `internal/builtin`'s
  `DOSBoxPureVersion` must match; `doszer version` lists it, redumper
  and the Windows SDL DLLs, read from their version resource, via
  `builtin.Programs`), for linux/amd64 and linux/arm64 (zig
  `c++ -target <arch>-linux-gnu.2.28`: static C++ runtime, glibc 2.27+
  as measured, any host) and windows/amd64 (MinGW-w64, plus
  sdl2-compat's `SDL2.dll` and `SDL3.dll`). No macOS support (dropped
  from releases, revisit if someone can build and test a core with
  Apple's SDK). The arm64 core is untested on hardware.
- Until doszer is set up (`config.Configured`: a config file exists), it
  writes no data of its own: `run` saves into a temporary folder removed
  after the session, the window keeps play time in memory. Caches (the
  extracted core, Redump's datfile) are not data and are kept. The
  window's first run offers portable, user profile or neither (the
  model of the sibling net-scope's config location dialog).
- `install` and `run` run only the built-in frontend. RetroArch and
  standalone DOSBox Pure support was removed: driving an external
  frontend meant writing its configuration and option files and guessing
  at its directories. doszer reads no frontend's configuration, with one
  exception: RetroDECK's `retrodeck.json` (`paths.bios_path`, `roms_path`,
  `saves_path`; `rd_home_path` for `export`'s default root, else
  `~/retrodeck`), read-only, as the last fallback for the system directory
  (after `paths.system`, `./system` and `system/` beside the executable),
  for the ROM directory (after `paths.roms`, `./roms`, `roms/` beside it) and
  for `run`'s save directory (after `paths.saves`, `./saves` and `saves/`
  beside the executable): `<saves_path>/<archive's folder>` for an archive
  under `roms_path`, matching RetroArch's sort-by-content-directory, so
  `run` shares saves with RetroDECK. `install` never searches: its
  session saves are throwaway. The staged
  binaries are gitignored; each platform's `MANIFEST` placeholder stays
  tracked so `go:embed` always has a directory. Upgrading DOSBox Pure
  means re-checking the DOSBox Pure facts below against the new source.
- Embedded programs (internal/builtin, run as separate processes):
  redumper for `dump`, its official release binaries pinned by tag and
  SHA-256 (`REDUMPER_REF` in the Makefile, `RedumperVersion` must match).
  It's always run with `--auto-detect` (sector order detection, which
  only acts on generic drives - e.g. a drive whose firmware revision
  isn't in redumper's database, matched exactly, `drive.ixx`
  `drive_find_in_database`) and from its work directory with relative
  paths, so nothing needs translating for the Windows build under WSL.
- Embedded guest programs (`internal/builtin/data/guest`, run inside
  DOSBox Pure, not on the host; `make guest`): RunExit for `prepare
  shell` (16-bit, Windows 3.x) and PRESSKEY for `prepare os` (32-bit,
  Windows 95+; no place in a 3.x shell), each official release binary
  and licence pinned by tag and SHA-256 (`RUNEXIT_REF`/`PRESSKEY_REF`;
  `RunExitVersion`/`PresskeyVersion` must match).
- Redump's PC datfile is embedded as a snapshot (`make dat`, gitignored,
  converted to a compact gzipped size/SHA-1 list: 5 MB against Redump's
  14 MB zip) and refreshed at run time (weekly, cached). It isn't
  committed: Redump states no redistribution terms.
- External programs: only `ffmpeg`, for Ogg Vorbis encoding (no maintained
  pure-Go encoder). Invoke it with `-fflags +bitexact` (fixed Ogg stream
  serial numbers) and `-flags +bitexact` (no encoder version string):
  with both, two builds produce byte-identical Ogg files.
- `internal/zipw` deflates at `flate.BestCompression` (level 9) itself,
  in parallel: input is split into 1 MiB blocks, each primed with the
  previous 32 KiB as its dictionary and sync-flushed, concatenated in order
  (pigz's scheme; `deflate.go`). Output depends only on the input, not on
  the CPU count. Measured on a local Descent II build: 28.8s to 7.1s on 32
  CPUs, for 5.6 KB more output on 320 MB. `build.writeArchive` also
  prepares entries concurrently (`zipw.Prepare`, up to one per CPU ahead
  of the entry being written, written in path order; one semaphore bounds
  Deflate blocks across all of them): Antara's 1235 small files built in
  1.0s instead of 4.6s, with byte-identical output. Block sizes must stay
  exact - a buffer grown with `append` once let blocks exceed 1 MiB by
  the runtime's size-class rounding (`TestDeflateShortReads`).
  `archive/zip`'s built-in compressor uses level 5 (`register.go`'s
  `newFlateWriter`), not even `flate.DefaultCompression` (6). It writes
  every entry through `CreateRaw` with CRC-32 and sizes in the local
  header and no data descriptor - `Add` computes them first (a stored
  seekable source is read twice; anything else goes through a spool,
  in memory up to 32 MB, then a temp file beside the output) - so an
  entry's bytes are the same whether `Add` compressed it or `AddRaw`
  copied it through, and repacking a doszer archive reproduces it
  byte for byte, the archive comment included (spec §8.4: name, doszer
  version and homepage, `build.Provenance`; no date, so one version's
  builds of one source are the same file). Still
  weaker than a multi-pass encoder like 7-Zip's - investigated going
  further (see Resolved questions) and found no responsible option yet.
- Manifest fields use `omitempty` (`internal/manifest/manifest.go`) so a
  re-serialized manifest (`internal/build`'s `effectiveManifest`, used via
  `addRuntimeFiles` by both `build` and `repack`) doesn't emit every unset
  field as noise (`exec = ''`, `extract = []`, etc.) - confirmed against
  go-toml/v2 to omit a whole empty table, not just an empty scalar, before
  relying on it.
- Output: `cmd/doszer` prints through `stdout`/`stderr` (`runlog.Stdout`/
  `Stderr`), never `fmt.Printf` or `os.Stdout` directly, so a recorded
  run's transcript has every line. A choice doszer makes on its own (a
  boot model, a start program, a folder) goes through `runlog.Decide`
  with its reason, and the command line the window runs carries it as an
  explicit flag, so replaying a run's commands doesn't depend on the
  choice coming out the same.
- Errors: wrap with context, return to `main`, which prints
  `[YYYY-MM-DD HH:MM:SS] ERROR: <message>` to stderr and exits 1. Validation
  collects every error and reports them together (`errors.Join`).
- Commands and options follow the patterns in `cmd/doszer/main.go`: one
  `pflag.FlagSet` per command (`newFlags`, `parse`), GNU-style - long
  `--option[=VALUE]`, short forms only for `-n`/`--dry-run`,
  `-f`/`--force`, `-h`/`--help` (and top-level `-V`/`--version`), options
  before or after arguments, `--` ending them. `newFlags` gives every
  command `--format` (`setFormat`): a command with a result
  (`dataCommands`) encodes it under a structured format, through a
  struct tagged alike for json, yaml and toml. Help is hand-written,
  man-page brief, uppercase placeholders (`SOURCE`, `FILE`), shared option
  lines in `flag*` constants.
- doszer is a packaging tool; its window's game list and player exist to
  test archives. A window feature either shows what an archive holds
  (manifest data, its icon, notes) or makes testing it easier (launching,
  dependencies, verify, lint). Library features that need outside data
  (genres, summaries, artwork from third-party sources) are out of
  scope, unless they come into an archive through the packaging
  pipeline.
- Text to read is selectable (`stext`/`smono`/`selAdd` into a region,
  `sepWrap` for a wrapped line's rest, `sepColumn` for a label's value),
  so it copies as it would be typed: a command line wrapped to fit pastes
  as one line. What is clicked (buttons, list items, links) isn't: a
  drag-select there would fight the click.
- Lists select several items through `multiSel` (Ctrl/Shift+click, drag
  from an item); a right click keeps a selection holding the item and
  opens the selection's menu. Deleting archives or system files is the
  one window action that isn't a doszer command (os.Remove, confirmed,
  naming the games left unable to start).
- Window text is terse, like help output: a title, a label or a short
  line, never a sentence explaining what the user can see for
  themselves ("Credits", not "doszer and the programs it embeds:").
  Menu items are short nouns or verbs ("Environment", not "Show doszer's
  environment"); one place per action (no menu item duplicating a
  toolbar button or another menu's link). Nothing moves when the user
  clicks or ticks something: no note or row that appears with a
  checkbox, no button whose label (and so width) changes with state.
- Every configuration setting is also available as a flag. Precedence:
  flags, `<source>/DOSZ.TOML`, `config.toml` (beside the executable
  when portable, else `$XDG_CONFIG_HOME/doszer/`), defaults. Never the
  working directory's: a `config.toml` there is another program's.
- Input is hostile: archives, disc and disk images, CUE sheets, icons and
  config files may be crafted. Never allocate from a size a header
  claims before checking it against the file (read the last byte first,
  as `fat`, `vhd` and `iso9660` do) and a cap; walk directory structures
  with a visited set (`iso9660.Walk`); never join a name from a file
  onto a host path without checking it is one plain component; check a
  copied-through entry's CRC (`zipw.AddRaw`); validate before writing,
  and remove partial output on failure. Text printed goes through
  `runlog`, which escapes control characters. A QA pass (2026-11-29)
  found each of these; its repro inputs build programmatically in tests.
- Tests are table-driven. Build test fixtures (disc images, ZIPs, disk images)
  programmatically in tests; do not commit binary game data.
- Commit every big change - a fix, feature or refactor, with its spec,
  tests and docs - as soon as it is done and `make vet` and `make test`
  pass, without waiting to be asked. Commit to `main`, one commit per
  change: a subject line saying what changed, then a body saying why,
  citing the DOSBox Pure source where behaviour depends on it.

## DOSBox Pure facts

Verified against DOSBox Pure 1.0 Preview 8 source (now at
`codeberg.org/schelling/dosbox-pure`; the GitHub repository is only a
pointer to it).

| Topic | Behaviour | Source |
|---|---|---|
| `AUTOBOOT.DBP` line 1 | Program path (`RUN_EXEC`), `S*<shell>`, `O*<image>`, `I*<machine>` or `V*<variant>` | `dosbox_pure_run.h`, `ReadAutoBoot` |
| `AUTOBOOT.DBP` line 2 | Frames to skip; only used when line 1 selects a startup mode | `ReadAutoBoot`, `autoboot.use` |
| `AUTOBOOT.DBP` line 3 | Disc image label to mount at startup; works without a startup mode | `ReadAutoBoot` |
| `O*`/`S*` paths | Relative to the system directory, extension omitted, exact case-sensitive match | `ReadAutoBoot` |
| OS image and shell discovery | Recursive scan of the system directory; `DOSBoxPureMidiCache.txt` caches the list | `dosbox_pure_libretro.cpp` |
| Parent marker | Zero-byte root entry `<name>.parent`; parent resolved in the archive's directory; chains allowed. Two or more markers: the archive is refused ("DOSZ file has multiple parents"); a non-empty `.parent` file is ordinary content | `src/dos/drive_zip.cpp`, `zipDriveImpl`, `Open` |
| Start menu | Lists every `.EXE`/`.COM`/`.BAT` on C:, then on the other drives (a disc), alphabetically; the first is selected. `AUTORUN.INF` isn't read, so a hybrid disc's Windows `AUTORUN.EXE` is often the default | `dosbox_pure_osd.h`, `RefreshList`, `FileIter` |
| `DOSBOX.BAT` | Run instead of the start menu; bypasses `AUTOBOOT.DBP` | `dosbox_pure_libretro.cpp` |
| Shell startup | `WINDOWS.BAT`, then `AUTOEXEC.BAT`, then `WINDOWS\WIN.COM` (the first that exists, only it: a `WINDOWS.BAT` sets `PATH` itself). When it ends, `PUREMENU -FINISH` closes the core under `menu_time` `0` with an `AUTOBOOT.DBP` startup mode | `dosbox_pure_run.h`, `RunShell`, `BatchFileExec`; `dosbox_pure_osd.h`, `Menu::Run` |
| OS image model | Archive content is a synthesized FAT disk (D:); CD images appear as E: | `src/ints/bios_disk.cpp`, `fatFromDOSDrive` |
| Save files | C: changes for ZIP content: `<save dir>/<content>.pure.zip`. OS image C: diff: `<content>-CDRIVE.sav`. D: disk: `<content>-<HASH>.sav` | `DBP_GetSaveFile` |
| CD audio in CUE | PCM WAV and Ogg Vorbis only (`stb_vorbis`) | `src/dos/cdrom_image.cpp` |
| Large deflated files | Random access requires full decompression once; an index is cached in the save | README |
| `dosbox_pure_bootos_ramdisk` | `"false"` Keep (default: C: writes go into the OS image), `"true"` Discard, `"diff"` Save Difference Per Content. Only affects C:. Under `true` and `diff` the image is opened read-only (`MountOSIMG` with `needwritable` false); `true` keeps C: writes in memory for the session only (`imageDisk::Write_AbsoluteSector`'s `discard` branch stores every write, so dynamic VHDs are safe), `diff` keeps them per content, accumulating - including Windows' unclean-shutdown marker from a session closed while it ran, which makes every later boot offer Safe Mode. Authoring images uses Keep; spec §12's `true` is the production setting (e.g. RetroDECK) and `run`'s; `install` uses `diff` for its one-off session, to read C: back | `core_options.h`; `dosbox_pure_run.h`, `RunBoot`; `src/ints/bios_disk.cpp` |
| D: changes (OS image model) | Saved to `<content>-<HASH>.sav` under every ramdisk setting; only `dosbox_pure_bootos_dfreespace` = `discard`/`hide` disables it | `dosbox_pure_run.h`, `RunBoot`; `DBP_GetSaveFile(SFT_VIRTUALDISK)` |
| `diff` on a dynamic VHD | Loses writes: `Write_AbsoluteSector` compares a written sector against the image *file's* bytes at `sector*512` (not the VHD's sector) to decide if it changed; a match (typically an all-zero sector where the file holds zeros) is not saved, or frees a saved one, and reads back as the VHD's old content. Raw `.img` and fixed VHDs are unaffected (sector N at `N*512`). Seen live: install sessions on a dynamic Win98 VHD lost files' zero-padded last sectors and corrupted directory/FAT sectors; `install` refuses a dynamic VHD | `src/ints/bios_disk.cpp`, `imageDisk::Write_AbsoluteSector` |
| `.sav` disk diff format | `FFDD\x01`, then records of a little-endian u32 sector number + 512 bytes; sector `0xFFFFFFFF` is a freed slot. Used for D: (over the disk `fatFromDOSDrive` synthesizes from the content) and for C: under `diff` (`<content>-CDRIVE.sav`, over the OS image) | `src/ints/bios_disk.cpp`, `differencingDisk`, `imageDisk::SetDifferencingDisk` |
| Synthesized D: disk | `fatFromDOSDrive` builds a FAT disk from the content's DOS view: directory order is `zipDrive`'s hash map slot order (`BaseHashMap`, FNV-1 over sign-extended chars), short names come from `DBP_Make8dot3FileName`/`IncrementName` and are then regenerated Windows-style (`~N`) for long-named entries. Root holds the volume label (`Set_Label` form of `<name, ≤7 chars>-<ext>`). Hidden from D: `AUTOBOOT.DBP`, `PADMAP.DBP`, `FRONTEND.DBP`, `DOSBOX.CON`, `*.SKC`, and mountable images (ISO/CHD/CUE, validated IMG/IMA/VHD/JRC) except one sharing a CUE's name | `src/ints/bios_disk.cpp`, `fatFromDOSDrive`; `src/dos/drive_zip.cpp`; `dosbox_pure_libretro.cpp`, `DBP_GetSaveFile`, `init_dosbox_parse_drives` |
| D: save hash | The `<HASH>` in `<content>-<HASH>.sav` is a CRC32 chained over every unhidden path, size, date, time and attributes (seeded with `dfreespace`); it is also the disk serial, so the name identifies exactly which content layout the diff belongs to. `DOSZ.TOML` is on D:, so any repack that changes the manifest (Edit, Gamepad, Save/Find IDs) gives a new hash: the old D: save stays behind, not applied - and couldn't be, its sectors belong to the old layout. Unless the sizes hold: DOSZ.TOML and DOS.YML are padded to 4096 bytes (spec §8.3, §6.8.3), so an edit that keeps every D: file's size keeps the hash and the layout, and the save applies (probe: a rename plus [ids] repack, the second session saw the first's D: file). The window asks only when a size changes (staleDSave, sameSizes: Edit, Gamepad, Save/Find IDs, Change > Boots; Parent always) | `DBP_GetSaveFile(SFT_VIRTUALDISK)` |
| Per-content options | Standalone only (`#ifdef DBP_STANDALONE`): applies a `FRONTEND.DBP` JSON object in the content root as option overrides (and reboots to apply them); hidden from D: in both builds. The libretro core ignores it | `dosbox_pure_libretro.cpp`, `init_dosbox`, `DBPS_ApplyConfigOverrides` |
| libretro identity | `library_name` `DOSBox-pure` (RetroArch's per-core save/config subfolder), `need_fullpath`; saves go in the frontend's save directory (`RETRO_ENVIRONMENT_GET_SAVE_DIRECTORY`), OS images and shells in its system directory | `dosbox_pure_libretro.cpp`, `retro_get_system_info`, `DBP_GetSaveFile` |
| Unchanged files in `.pure.zip` | A file written with content identical to the original (same size and bytes) is left out of the save, so rewriting a file unchanged is no change | `src/dos/drive_union.cpp`, save loop ("If content matches, don't store in save file") |
| `.pure.zip` save | ZIP of changed/added files by DOS path, plus `FILEMODS.DBP` lines `DELETE|path`, `REDIRECTFILE|target|source`, `REDIRECTDIR|target|source` | `src/dos/drive_union.cpp`, `Union_Modification`, `ReadSaveFile` |
| VHD support | Fixed and dynamic only (a parent name is rejected); a dynamic block sector whose bitmap bit is clear reads as zeros even if the file holds bytes there | `src/ints/bios_disk.cpp`, `sparseVhd::Init`, `sparseVhd::SeeBlock` |
| CUE `FILE` type | `BINARY` reads raw sectors; any other type opens an `AudioFile`, which detects RIFF/WAVE (16-bit PCM only) or OggS from the file's own header (`C_SDL_SOUND` is undefined in `include/config.h`) | `src/dos/cdrom_image.cpp`, `LoadCueSheet`, `AudioFile::AudioFile` |
| CUE `PREGAP` | Adds to the track's start without reading data; an INDEX 00 span in a track's own FILE is skipped and *not* counted toward position | `src/dos/cdrom_image.cpp`, `AddTrack` |
| BIOS power-off | Windows' shutdown powering off (APM) calls `DBP_OnBIOSPoweroff`: the core resets and runs `PUREMENU -FINISH`, which closes it under `menu_time` `0` | `dosbox_pure_libretro.cpp`, `DBP_OnBIOSPoweroff`, `retro_run` |
| `PADMAP.DBP` | Read from C:'s root at startup (`init_dosbox_parse_drives`), before an OS image boots, so it works under every boot model; hidden from D:. Byte `0`, then per port a binding count and bindings `id \| (n-1)<<6` + action codes (2 per action for stick axes 16-19; wheel items id 20). Applies to ports in "Gamepad Mapper" mode, ahead of every other mapping. The mapper writes it back to C: (the save) on change, and deletes it when every port is back at its default | `dosbox_pure_pad.h`, `DBP_PadMapping::Load`/`Save`/`Apply`/`SetInputDescriptors`, `BindDecoder` |
| Action codes | 1-102 DOSBox `KBD_KEYS` (`DBP_YMLKeyCommands` names); 200-230 `DBP_SpecialMappings` (mouse, joystick, 225 menu, 226 wheel, 227-230 port N while held, which copies port N's binds onto the pad while held) | `dosbox_pure_libretro.cpp`; `dosbox_pure_osd.h`, `DBP_WheelShiftOSD` |
| `DOS.YML` | Read from the content root (not from the save under strict mode); `input_pad_<control>: keys+... Label` and `input_wheel_<n>:` become the "Content Provided Mapping": port 1's default without `PADMAP.DBP`, replacing the built-in game database, and the source of labels, matched by a binding's exact actions on any port. Applied as a preset, so L3 stays the menu. Not hidden from D:. In releases since 1.0-preview2; undocumented upstream (`keyb2joypad.yml` uses the same keys) | `dosbox_pure_run.h`, `DOSYMLLoader`; `dosbox_pure_pad.h`, `ParseInputYML`, `FindAutoMapButtonLabel`; `src/dos/drive_patch.cpp`, `AppendYML` |
| `DOS.YML` hardware keys | `cpu_type` (`auto`, `generic_386`/`486`/`pentium`/`pentium_mmx`), `cpu_cycles`, `cpu_hz`, `cpu_year` and their `cpu_max_*` forms (a year sets cycles by `DBP_CyclesForYear`; 8192+ cycles switch to the dynamic core), `mem_size`, `mem_xms`, `mem_ems`, `mem_umb`, `mem_doslimit`, `video_card` (`generic_svga`/`hercules`/`cga`/`ega`/`vga`/`tandy`/`pcjr`, `svga_s3_trio`, `svga_tseng_et3000`/`et4000`, `svga_paradise_pvga1a`), `video_memory`, `video_voodoo`, `video_cga_composite`, `volume_*`, `sound_card` (`sb16`, `sb1`, `sb2`, `sbpro1`, `sbpro2`, `gameblaster`, `none`), `sound_port`/`irq`/`dma`/`hdma`, `sound_midi`/`mt32`/`sc55` (`true`, `false` or a soundfont/ROM name), `sound_gus`, `sound_tandy`. A key a setting can't take is a logged "Error in DOS.YML" line, skipped. Settings that need a restart reboot the core once at start. A lone archive's root `DOS.YML` is read; the libretro core reads it too | `dosbox_pure_run.h`, `DOSYMLLoader::ProcessKey`, `Parse`, `ParseCPU`; `src/dos/drive_patch.cpp`, `patchDrive::ActivateVariant` |
| `DOS.YML` run keys | `run_path` (program to start, as `AUTOBOOT.DBP` line 1's; an `AUTOBOOT.DBP` startup wins), `run_boot`/`run_mount` (a disc or floppy image in the content by name: boot it, or only mount it), `run_utility: true` (a variant that doesn't become the auto start), `run_input` (keys typed from startup: characters, `(KEY)` names from `DBP_YMLKeyCommands`, `(KEY:down)`/`(KEY:up)`, `(WAIT:ms)`, `(WAITMODECHANGE)` - until the video mode changes, 30 s at most -, `(DELAY:ms)` between keys, 70 ms by default). `run_input` runs under any startup mode, `AUTOBOOT.DBP`'s `O*`/`S*` included, unless `AUTOBOOT.DBP` line 2 (skip) is set, which replaces it with a wait; while it runs, nothing is drawn, audio is dropped and cycles are capped at 1994's; it stops if the program ends (or after 5 s without one running) | `dosbox_pure_run.h`, `DOSYMLLoader::ParseRun`, `Run`, `ProcessAutoInput`, `PostInitFirstTime` |
| Variants | Root directories named `[Name]` with files and their own `DOS.YML` (added to the root's), offered in the start menu as launch configurations, `+` in a name making submenus and a `N#` prefix the order; `AUTOBOOT.DBP` line 1 `V*<name>` (or line 4) starts one. Only in an overlay layer - a `.dosc` beside the archive, or a parent/child chain - not in a lone archive | `src/dos/drive_patch.cpp`, `GetVariantIndex`, `LoadFiles`; `dosbox_pure_run.h`, `ReadAutoBoot`, `Run(RUN_VARIANT)` |
| `.dosc` overlay | A `.dosc` with the archive's name beside a `.dosz` (the last letter swapped) is laid over it: its files, `DOS.YML`, `[variant]` directories, and binary patches (`.IPS`, `.BPS`, `.XDE`, `.VCD`, `.XOR` named after the file they patch, applied to it). Loading the `.dosc` as content loads the `.dosz`, a trailing ` [VARIANT]` in its name removed. Not for `.dosp` | `src/dos/drive_zip.cpp`, `zipDrive::MountWithDependencies`; `dosbox_pure_libretro.cpp`, `DBP_Mount`; `src/dos/drive_patch.cpp`, `GetPatchSrc` |
| `.savename` | A root file `<name>.savename` makes C: saves go to `<name>`'s save files instead of the content's own: archives that share one save | `dosbox_pure_libretro.cpp`, `DBP_GetSaveFile` (`SFT_SAVENAMEREDIRECT`) |
| Controller ports | 8 (`DBP_MAX_PORTS`); standalone puts all in mapper mode, RetroArch only those whose device type is "Use Gamepad Mapper" (the default) | `dosbox_pure_libretro.cpp`, `DBP_PadMapping::SetPortMode` |
| Disc image list | Every ISO/CUE/CHD/... in the content is listed, except an image sharing a CUE's name minus extension (so `<base>.iso` beside `<base>.cue` is hidden) | `dosbox_pure_libretro.cpp`, "Filter image files that have the same name as a cue file" |

## libretro hosting facts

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
| Disc swapping | `SET_DISK_CONTROL_EXT_INTERFACE` (else the plain one): images are every disc and floppy image in the content (`dbp_images`); a swap is `set_eject_state(true)`, `set_image_index`, `set_eject_state(false)`, called between `retro_run`s (it pauses the core's thread); `get_image_label` names the image file. Headless probe on a 3-disc archive under the OS image model: disc 2 mounted | `retro_init`, `disk_control_callback`; probe, 2026-11-25 |
| Fast-forward | Read every `retro_run` through `GET_THROTTLE_STATE` (else `GET_FASTFORWARDING`). Fast-forward at rate 0 (unlimited, what the built-in frontend reports while Alt+F12 is held, as RetroArch does): up to 8 of 9 frames not rendered, cycles fixed at 10000 (real mode) or 30000 (protected), auto-adjust paused, MIDI delays skipped; the old cycles come back after. Without an answer the core never knows, and only the frontend's pacing changes | `retro_run`, `DBP_NeedFrameSkip`, `DBP_MidiDelay`; the frame-skip block before `DBP_SetRealModeCycles`'s callers |
| `FRONTEND.DBP` | Ignored by the core (standalone only), so the built-in frontend passes core options itself | `init_dosbox`, `#ifdef DBP_STANDALONE` |
| Gamepads | Ports 1-4 start in Gamepad Mapper mode (`dbp_port_mode`, set in `retro_init`), so the frontend need not call `retro_set_controller_port_device`. Each bind is read with `input_state(port, RETRO_DEVICE_JOYPAD, 0, id)` or, for sticks, `RETRO_DEVICE_ANALOG` index 0/1 id 0/1; analog-mapped buttons ask `RETRO_DEVICE_INDEX_ANALOG_BUTTON` first and fall back to the joypad when it's 0. The built-in frontend answers from SDL GameControllers, port N the Nth connected (internal/gamepad) | `retro_init`; `retro_run`; `dosbox_pure_pad.h`, `SetPortMode` |
| Analog range | Stick axes must stay within -0x7fff to 0x7fff (libretro.h): SDL's -32768 (fully up or left) wraps in `Bit16s dirval = val * dir` to -32768, below the 12000 key threshold, so a stick bound to keys released at full tilt; `internal/gamepad` clamps it | `DBP_InputBind::Update`; live, 2026-11-27 |
| Host cursor | Hidden while the mouse is captured (a transparent SDL cursor, `SDL_ShowCursor` as fallback), shown (the system arrow) while it isn't: released with Ctrl+F10, a hidden cursor left the user unable to see it over the window. Works on Windows; under WSLg the pointer stays visible (WSLg draws it through its RDP client, which ignored both), so test mouse feel with the Windows build | live tests, 2026-11-24/25 |

`internal/libretro`'s `TestProbe` runs real content headless and saves a
screenshot every few seconds (`DOSZER_PROBE_CONTENT`, `_SYSTEM`, `_OUT`,
`_FRAMES`, `_EVERY`; `_RAMDISK` for `bootos_ramdisk`, default `diff`;
`_PACED` to run in real time; `_SWAP` a frame after which to swap discs; `_KEYS` keys to press, `FRAME:KEY,...` with names such as `down*5`, `enter`, `text=c:\game`, which drives the start menu and an installer under `_PACED`): how to see what a game does in an OS image
session without a window, e.g. a startup script that leaves the screen
black. It logs the frame at which the core closed the session, if it did.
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

## Status

| Command | State |
|---|---|
| `init` | Implemented; without a boot model it picks one from the programs' needs (internal/platform), which matched the hand-chosen model of all five local test sources |
| `make` | Implemented; a real game ZIP (extract, init, build), a folder and a doszer archive (repack) checked, not yet a CD with --install |
| `build` | Implemented |
| `install` | Implemented; live plain and OS image (`--drive c`) sessions passed under standalone DOSBox Pure (before its support was removed); built-in frontend checked with the real core (headless test on Linux and on Windows via WSL interop, and a window under WSLg), no full live install yet; `--from` checked on a real D: save (Next steps) |
| `start` | Implemented |
| `run` | Implemented; not yet played live |
| `repack` | Implemented |
| `manifest` | Implemented |
| `child` | Implemented; a child of the windows3x set's BOWEP built and verified, not yet played |
| `convert` | Implemented; checked on the RetroDECK windows3x set (BOWEP.shell to .dosp, 13 legacy games re-pointed and given manifests) |
| `set` | Implemented |
| `verify` | Implemented |
| `lint` | Implemented |
| `export` | Implemented (layouts: retrodeck, plain); checked into a scratch folder, not yet onto a Steam Deck |
| `prepare` | Implemented. `shell`: a prepared real Win3.1 shell ran a program through RunExit and closed DOSBox Pure (headless probe). `os`: a prepared real Win98 image booted to Program Manager's generated Tools group (icons re-extracted) and ran a `WINDOWS.BAT` with PRESSKEY (headless probe); registry presets imported in a hidden boot and checked in the hives (2026-11-28) |
| `info` | Implemented |
| `deps` | Implemented; checked on a real parent chain (RetroDECK windows3x: games over BOWEP.shell over the Win31 shell) |
| `env` | Implemented |
| `logs` | Implemented; checked on a scratch portable setup (init, build, repack, set; export redacted), not yet on a real game |
| `config` | Implemented |
| `gui` | Implemented: Dashboard, Library (Games, Parents, Systems), Logs, Settings, first-run dialog; Logs and the dashboard's recent builds rendered (TestScreenshot, DOSZER_GUI_LOGS) from scratch runs; every page rendered on Linux (WSLg) and Windows (TestScreenshot), setup choices tested; launching a game, Browse and saving settings not yet tried live |
| `associate` | Implemented (Windows, HKCU); dry run checked on Windows, not yet applied live |
| `version` | Implemented |

Manifest parsing and every manifest rule in specification §11 are
implemented and tested. `build` implements §6 in full and enforces the
archive-content rules of §11 (shell-owned files, `DOSBOX.BAT`).
`verify` (`internal/verify`) applies those same rules, plus §6.4's
conversion (via `build.UnconvertedMedia`), §7.3's media matching as
warnings (via `build.ArchiveMedia`, `verify.Check`), §8's
determinism checks, §6.6's text normalization, §6.7's exclusions, and
§6.8's runtime files - checking their *content* against what the embedded
manifest implies (e.g. AUTOBOOT.DBP's bytes must match
`build.BuildAutoboot(&m.Boot)` exactly, not just exist), to an already-built
archive and its embedded manifest - including one not built by doszer.
`build.ValidateArchiveContent`, `build.ShouldStore`, `build.IsTextFile`,
`build.NormalizeCRLF`, `build.IsExcluded`, `build.NeedsAutoboot` and
`build.BuildAutoboot`, `build.BuildPadmap`, `build.BuildDOSYML` and
`build.MediaDates` (§8.2's disc date: a disc image's files are dated by
its first data track's PVD volume creation date) are
exported from `internal/build` specifically so
`verify` (and `repack`) can reuse them rather than duplicate the rules.

`[[extract]]` and media identification (§7) are implemented:
`locateMedia` (`internal/build/media.go`) matches each declared
`[[source.media]]` entry to a disc image among the collected files (a CUE
sheet, or a bare `.iso` as one data track; a `WAVE` file's tracks hash only
its PCM `data` chunk) by track layout plus every verifiable hash. It works
over the `fileSet`, so `build` runs it on the source and `repack` on the
archive's own entries. Tracks in lossy files (Ogg) can't reproduce their
hash and are skipped with a warning (`cue.ResolvedTrack.Verifiable`). A
media nothing matches fails the build only if `[[extract]]` references it,
otherwise it's a warning naming any same-layout, different-hash images.
`[[extract]]`'s `from` path is then resolved through `internal/iso9660`
against the matched media's data track (materialized to a temp file,
kept until the archive is written: an extracted file is a byte range of
it, `rangeEntry`, never read into memory - a whole-disc extract of
Descent II peaked at 268 MB, down from 773 MB).

`repack` (`internal/repack`) rebuilds an archive from nothing but a
manifest - no source directory, since none is available. By default that
manifest is the one already embedded in the archive; `--manifest` supplies
a different one instead (an edited copy, or one retrofitted onto an
archive with no embedded manifest at all - the input no longer needs a
`DOSZ.TOML` of its own). The archive's own entries stand in for §6.1's
collect step (extract doesn't apply - whatever it produced is already in
the archive - but the archive's disc images are verified against
`[[source.media]]`), then §6.2 onward runs
exactly as it does for `build`: `build.Run` and `build.Repack` now share a
`runPipeline` helper, so trim, flatten, rewrite and §6.6 text normalization
genuinely apply, not just the runtime-file regeneration. This matters for
retrofitting a manifest onto a legacy (non-doszer) archive, not only for
re-packing one doszer already built - an earlier version of this command
only regenerated the runtime files, silently skipping
layout.trim/rewrite/§6.6 against a freshly inserted manifest, which a real
retrofit attempt caught. It also canonicalizes an archive that didn't
conform to §8's determinism to begin with, since output always goes
through the same `internal/zipw` writer `build` uses.

An entry the pipeline never reads or changes, and whose store decision
(§8.1) still matches the compression method it already had, is copied
through in its already-compressed form (`build.RawSource`,
`zipw.Writer.AddRaw`, `archive/zip`'s `OpenRaw`/`CreateRaw`) instead of
being decompressed and recompressed - repack's main cost on an archive
most of whose content a given run leaves untouched. Measured on a real
1.7 GB, 1246-entry archive (stored, uncompressed disc images): 57s when a
test manifest's `pack.store` didn't match the input's actual stored
extension (every entry recompressed, since the store decision changed),
7.5s once it did (nearly all entries passed through raw). A passed-through
entry is written exactly as `zipw.Add` would write it fresh, so repacking
a doszer-built archive is byte-for-byte identical (up to the archive
comment's doszer version, when repacked by another): checked on four real
archives (a legacy archive's first repack canonicalizes it; the second
reproduces the first).

`renameMediaCue` (`internal/build/medianame.go`) is the part of §6.4 this
implements now: a CUE sheet whose track layout (audio/data sequence, read
directly from its text - not re-hashed) matches a declared
`[[source.media]]` entry is renamed to `<name>.cue` (or `<name> (<id>).cue`
if more than one matches), updating `boot.disc` to match if it referenced
the old name. It runs for both `build` and `repack`, since a legacy
archive's over-long, dump-specific CUE name (e.g. a Redump filename with
region/version tags) is exactly what a retrofit needs fixed, not only a
fresh build. It keeps the sheet's directory, since its `FILE` names are
relative to it.

`convertMedia` (`internal/build/convert.go`) is the rest of §6.4, run
right after `renameMediaCue`. It plans every CUE sheet whose files are
all in the build (`cue.ResolveWith` against the fileSet), then runs the
conversions in parallel and applies them. Each converted track's output is
exactly its §7.2 normalized content (`cue.ResolvedTrack.Normalize`), so a
WAV/ISO build re-hashes to the manifest's own track hashes. A sheet already
in converted form plans to nothing, which is both what makes repack
idempotent and how `verify` checks §6.4 (`UnconvertedMedia`: "would §6.4
change this sheet?"). A 2048-byte data track that is already its whole
file is reused as the same `fileEntry`, so repack can still pass it through
raw. Entries are streamed through `fileEntry.openRange` (`RawSource.Open`
for an archive entry), never loaded whole: repacking a deflated 700 MB
disc image peaked at 19 MB RSS. Measured on a real 9-track disc
(418 MB data, 8 audio tracks): 30s to build with Ogg, most of it Deflate
on the ISO. A deflated archive entry can only be read from its start, so
a multi-track BIN is decompressed once, not once per track: `openRange`
keeps a part-read stream for the next in-order caller (§7.3's hashes),
and `materializeShared` decompresses a BIN that several conversion jobs
share to the build's temp directory first. A synthetic 225 MB, 16-track
deflated BIN/CUE repacked in 3.5s instead of 20.5s, byte-identical
(`TestStreamedSourceDecompressedOnce` counts the bytes read).

Tracks on disk are hashed concurrently (`verifyTracks`, `IdentifyMedia`);
an image in a compressed entry stays in order, for the reason above. For
a media an `[[extract]]` reads, `locateMedia` copies the first data track
to a temp file while hashing it (`teeTarget`), and a data track that is
already 2048-byte sectors on disk is extracted from in place
(`directISO`), so neither is read twice. `verify` reuses the CRC-32
result of every entry `build.ArchiveMedia` read through (`endChecker`
reads one byte past the end, since `archive/zip` checks only at
`io.EOF`), then checks the rest concurrently: a synthetic 297 MB archive
(300 files, two 16-track discs) verified in 2.1s instead of 4.6s.

## Next steps

Items 1-4 need someone at the machine (live sessions, RetroArch, a
Steam Deck); they come first. Item 6 can be done headless now. Item 7
waits on a game that needs it.

1. Play an archive with `doszer run` and run a live `install`: a
   plain CD install, and an OS image session (`bootos_ramdisk = diff`
   comes from `Config.Options`; check the image is untouched and C: lands
   in `-CDRIVE.sav`), on Linux/WSLg and as `doszer.exe` on Windows.
   Check keyboard (scancode table in `internal/libretro/keys.go`), mouse
   capture in Windows 9x, and audio. Checked live (2026-11-24/25, Windows
   build): Betrayal in Antara to its menu with audio and mouse, quitting
   closed doszer; keyboard in Recoil; Alt+F12 fast-forward through an
   install, and the status bar in Betrayal in Antara (2026-11-29). Not done yet: Ctrl+F10, gamepads
   (implemented 2026-11-27, internal/gamepad: the gamepad editor's
   detection and live view checked with an Xbox One controller on
   Windows, and Betrayal in Antara played with its mapping in doszer
   run, 2026-11-27),
   fullscreen, a Linux/WSLg session, `install`.
2. Finish the live `install` test against real DOSBox Pure. Passed
   (2026-11-13): a plain session (Descent II, 32 files from the
   `.pure.zip`), and an OS image session with `--drive c` on a fixed
   Win98 VHD (Betrayal in Antara: 1233 of 1234 files identical to a
   known-good install, `RESOURCE.WIN` differing only in setup choices;
   the image left byte-identical). Earlier runs on a dynamic VHD hit
   DOSBox Pure's lost-write bug (DOSBox Pure facts table), which
   `install` now refuses. Still unchecked live: a D: extraction, `--os`
   with a second image.
3. Specification §12's OS image startup (wiki "Windows 9x OS image").
   Passed (2026-11-14) with the Betrayal in Antara example on the Win98
   image, under `diff`: `WINDOWS.BAT`'s `QUICKRES_RUNDLLENTRY 640x480x8`
   switched modes without a restart prompt (no 256-colour warning), the
   game started maximized without a title bar, and quitting it shut
   Windows down and closed DOSBox Pure. It also ran on a Steam Machine
   under RetroDECK. Without Explorer as the shell, opening Control Panel
   shows a harmless "Cannot find the file" error with a garbled name;
   open the applets directly (`control desk.cpl`).
4. Gamepad mappings (`[[input.pad]]`, spec §5.9, §6.8.2-3): implemented
   and tested against byte layouts derived from the source, not yet live.
   Check in DOSBox Pure (`doszer run`, and RetroArch, ideally on a Steam
   Deck): that a generated `PADMAP.DBP` loads without "Corrupt gamepad
   mapping data" (in `doszer run` the core's errors now reach stderr and
   the run's transcript as "DOSBox Pure: ..."), bindings and stick axes behave, `DOS.YML` labels show in
   the Controller Mapper and the action wheel, `menu`/`hold_portN` work,
   and resetting the mapper falls back to the `DOS.YML` mapping. The
   Betrayal in Antara example has a mapping (from `ANTARA.HLP`'s hotkey
   list) to test with, under the OS image model.

5. (Resolved 2026-11-25.) OS image shutdown: `doszer run` closed after
   quitting Betrayal in Antara live (Windows build), and headless probes
   close too. The earlier probes hung because their `WINDOWS.BAT` printed
   output (DOSBox Pure facts, below the table); `prepare os` now
   redirects it.
6. (Done 2026-11-28.) `prepare os` registry presets: the new image is
   booted once, hidden, under Keep, with a `WINDOWS.BAT` running
   `REGEDIT /S` (`prepare/registry.go`); a black desktop by default,
   `--reg FILE` for more, every value checked in `USER.DAT`/`SYSTEM.DAT`
   afterwards. On the test Win98 image: 7s, a marker key in both hives
   imported, the result booted to Program Manager without Safe Mode. On
   a fresh install (Background unset): black desktop, against Windows'
   teal with `--no-reg`; the boot leaves only `C:\COMMAND.PIF`, which the
   report lists.
7. (Resolved 2026-11-28.) A 16-bit PRESSKEY for Windows 3.x launchers is
   unneeded: `[boot]` `input` (DOS.YML `run_input`) types keys at the
   emulator level under every boot model. Probed: DOS (a command typed at
   a nested COMMAND.COM), a Windows 3.1 shell through RunExit and the
   prepared Windows 98 image (Notepad given text, saved through its close
   prompt, then the session closed by itself - 3.6 s and 7.6 s of real
   time, since nothing is drawn while it types). A plain space stops
   `run_input`; it is written `(space)`, which manifest validation
   enforces. PRESSKEY remains for launchers whose timing varies: it waits
   for a window, `input` for a fixed time.
8. An AppImage release (`make appimage`, tester request 2026-11-30):
   a `.desktop` entry and the icon, for launchers that integrate
   AppImages into the start menu; bundle SDL2, which the Linux build
   otherwise loads from the system at run time.
9. Scraped metadata and media (low priority, 2026-11-30): an option
   (init, or its own command) to fill manifest details (description,
   developer, publisher, year, genre) and images (DOSZ.ICO, box art,
   screenshot, a launcher image) from ScreenScraper and other sources,
   found by `[ids]` and the Redump match, so they come in through the
   packaging pipeline (in scope by the window's rule above); `export`
   then writes them into RetroDECK's (ES-DE's) `downloaded_media` and
   gamelists. A D: save orphaned by a changed archive isn't a concern
   before 1.0; an advanced option to pick or import a save and
   associate it with an archive covers it. Open: spec fields first
   (§5); where images live (in the archive, or a sidecar beside it, by
   size); each source's terms (ScreenScraper needs a registered
   developer ID and a user account, and its media's redistribution
   terms decide whether images may go into a shared archive).
10. Runtimes and OS install (design agreed 2026-11-30, nothing
    implemented). Shells and OS images become *runtimes*: DOS (the
    built-in, implicit), a shell, an OS image. Testers confused a game
    disc with an OS disc and picked Windows 9x with no image present.
    - Import: one entry replaces Import a disc; the kind (game disc,
      game archive, `.dosz`, shell, OS VHD/IMG, install media) is
      detected and shown in an overridable dropdown; a dynamic VHD
      becomes fixed. The OS row lists the runtimes in the system
      directory plus "Set up…".
    - Names are the contract (DOSBox Pure resolves `O*`/`S*` by exact
      name), like BIOS file names, and not exempt from §9. Standard
      names and `provides` tags in the spec: DOS (dos), Windows 3.1
      shell (win31, dos), Windows 95 (win95, dos), Windows 98 (win98,
      win95, dos); other names allowed, not interchangeable.
    - `RUNTIME.TOML` (never `DOSZ.TOML`), in the OS image's C:\ root or
      the shell archive's root: name, provides, licence, provenance
      (recipe + media, so doszer can offer a rebuild); either
      `[[source.media]]` plus an `[install]` recipe, or `[image]` sha1
      for a prebuilt free runtime. Names, recipes and images are
      separate: several recipes per name. Recipes embedded (Win98 SE
      first) plus a user `runtimes/` folder in the config directory.
      §5.6 needs file-level hashes: rips differ (TOSEC's 98 SE ISO is
      612 KB bigger); Redump has no OS install CDs.
    - Win98 SE recipe: El Torito boot floppy with a rewritten
      AUTOEXEC, `\WIN98` copied to `C:\WIN98`, SETUP switches,
      `MSBATCH.INF` with an asked product key, a RunOnce shutdown so
      the session ends when Setup does, then `prepare os`. Win95 OSR2's
      CD isn't bootable (a boot floppy, or Setup from DOSBox Pure's
      DOS, unproven). Win 3.1 shell: `SETUP /H` in a plain session,
      captured, then `prepare shell`.
    - An imported VHD gets a `RUNTIME.TOML` in its copy, `provides`
      inferred from IO.SYS, PE versions and the registry, the user asked
      if unclear.
    - Game side: `[runtime]` `name` and `needs`; a missing runtime
      triggers its install. `tested` waits for a second compatible
      runtime. §12's startup contract generalises to the runtime's
      start file (`WINDOWS.BAT` for Windows).
    - Free runtimes: DOSBox Pure 1.0p8 has no IDE ATA disks
      (`C_DBP_ENABLE_IDE_ATA` undefined in `include/config.h`; ATAPI
      CD only), so hard disks are INT 13h only: Win9x copes
      (compatibility mode), ReactOS/NT and Linux can't write anywhere.
      FreeDOS only as an `[image]` test, never shipped. The free route
      is a DOS-hosted Win32 runtime planned in its own repository.
    - Next: a headless Win98 SE unattended install probe (`TestProbe`),
      then the spec.
11. Win32 import census (requested 2026-12-01, not started): read the
    import tables of every PE in a `.dosz` (EXEs and the game's own DLLs;
    skip Microsoft redistributables) and record the whole archive's
    dependency list (DLL, function name or ordinal, delay-load), plus
    threads/DirectDraw/DirectSound use and the count of non-8.3 names, in
    local metadata (cached; archives rarely change), with a summary across
    the library. It tells which archives a runtime such as dospe can run.
    `debug/pe`'s `ImportedSymbols` drops ordinal imports (used in
    `internal/install/dlls.go`), so parse the import and delay-import
    directories directly. A working draft (Go, stdlib, tests with
    zig-built fixtures) is in dospe's `tools/census`.
12. dospe name map (requested 2026-12-01, not started): when building an
    archive for the dospe runtime, rename long file names to dospe's
    hashed 8.3 names and write `C:\DOSPE\NAMES.MAP`, by importing dospe's
    `dospe-pack` module (package `namemap`; `replace` to `../dospe-pack` until it
    has a remote), never a copy of its logic. Spec: dospe
    `docs/longnames.md`. DOSBox Pure has no long-name API in DOS sessions.

`internal/config` is implemented (wiki "Configuration"); `build` and
`repack` consume `build.ogg_quality`, `install` and `run` the rest. With the OS image
session using "Save Difference Per Content", `install.templates` only matter for
`install --from` a whole `.vhd`/`.img`.

## Resolved questions

- **A database for what a game runs on.** Wikidata (CC0) was checked on
  2026-11-25 as a second opinion to the executable headers
  (`internal/platform`) and set aside: 2,535 games carry platform DOS
  (Q170434) and 377 MS-DOS (Q47604), 146k plain Microsoft Windows
  (Q1406), but Windows 3.x (Q737508) only 15 and Windows 95 (Q83370)
  none, so it can't tell the versions apart, which the headers do, and
  matching it by title would add false hits. MobyGames separates DOS,
  Windows 3.x and Windows (not 95 from 98), behind a free non-commercial
  API key: the better candidate, as an optional online lookup.

- **Keyboard aliases (WASD for the arrow keys, 2026-11-27): deferred.**
  DOSBox Pure has no keyboard-to-keyboard remapping: it dropped DOSBox's
  key mapper (no `src/gui/sdl_mapper.cpp`), its options remap only
  gamepads, and `DOSBOX.CONF` can't remap keys. A resident DOS program
  in the archive could swap scan codes through the BIOS keyboard
  intercept (DOSBox Pure's IRQ 1 handler calls INT 15h AH=4Fh with each
  scan code, `src/ints/bios_keyboard.cpp`), but games with their own
  INT 9 handler read port 60h directly - most action games, the ones
  WASD matters for - so it would silently do nothing there. Remapping in
  doszer's player alone would make archives behave differently in
  RetroArch. The one place a remap works for every game is the core,
  e.g. `DOS.YML` lines like `input_key_w: up` (it already reads DOS.YML
  for the gamepad, `DOSYMLLoader`); that's DOSBox Pure's to add, and its
  developer is to be approached, if at all, by the user, not by tooling.
  If it ships: one-way aliases only (never swaps, so a pad binding means
  what it says), and a warning where a pad binding uses an aliased key.
- **Launch variants (2026-11-28): not used.** DOSBox Pure offers a
  content's `[Name]/` folders (each with its own `DOS.YML` and files) as
  launch configurations, in an overlay layer only: a `.dosc` beside the
  archive, or a child archive (probe: a child's two variants listed under
  the start menu's "Select Game Configuration"). Choosing one, or another
  game of a pack, means the player working DOSBox Pure's menu, and an
  archive should start its game with no menu; one archive per game also
  keeps RetroDECK's list, scraping, saves and play time per game. Fixed
  settings go in `[machine]` and `boot.input`; PureDOS sets' DOSC
  defaults come in through init.
- **The action wheel drawn as a wheel: a Preview, not the list.** The
  editor's wheel area is about 100 pixels across and a wheel holds up to
  100 items, so the editor keeps a (scrolling) list; Preview draws the
  wheel full size, as DOSBox Pure lays it out.

Raised by a real retrofit attempt (repacking a legacy archive):

- **§8.2's fixed 1980-01-01 timestamp discarded original file dates.**
  Fixed: §8.2 now requires a collected or extracted file's own
  modification time (the source directory file's mtime, or the date
  recorded in the media's file system for an extracted one); only the
  three generated files (`AUTOBOOT.DBP`, the parent marker, `DOSZ.TOML`)
  use the fixed epoch, since they have no source of their own.
  `internal/zipw.Writer.Add` takes the modification time per entry now,
  converting it to MS-DOS date/time fields directly (never
  `FileHeader.Modified`, for the same extra-field reason as before) and
  clamping to the representable 1980-2107 range. `fileEntry` carries this
  through `internal/build`'s pipeline - `rewrite`/`normalizeText` preserve
  it when they change content, `collect` reads it from `os.DirEntry.Info`,
  `internal/iso9660` parses it from each Directory Record's recording
  date/time field (ECMA-119 §9.1.5), and `repack` carries forward whatever
  was already on the input archive's own entries: their MS-DOS date/time
  fields (`zipw.DOSModified`), the only timestamp DOSBox Pure reads, never
  `zip.File.Modified`, which prefers an extended timestamp field (UTC)
  and so shifted a Windows-made archive's dates by its maker's time zone. `verify` checks the
  epoch only on the three generated files, not on an ordinary entry, since
  it has no independent way to know what an arbitrary file's timestamp
  should be.
- **Deflate trails a multi-pass encoder (e.g. 7-Zip) by about 6%**,
  even at `flate.BestCompression`. Investigated going further and decided
  against it, for now:
  - A pure-Go zopfli port (`foobaz/go-zopfli`) exists but has no stated
    license, no dated commits or releases, and reports ~100 kB/s
    throughput - for a game's largest files (a data track can be
    hundreds of MB), that's minutes added to every build, not a one-time
    release cost.
  - `klauspost/compress/flate` is a maintained, permissively-licensed,
    widely-adopted drop-in, but its own docs note that "the size of
    actual Write calls will affect output size" - a real determinism
    risk for a spec whose own §8.2/§9 exist specifically to guarantee
    reproducible output - for a reportedly modest, data-dependent ratio
    gain, not a zopfli-level fix.
  - Shelling out to a second external binary (7z or similar) would
    contradict this file's own "only ffmpeg" convention above; that's a
    bigger, deliberate convention change, not a silent addition.

  Measured on 2026-11-13 (`klauspost/compress` v1.20.4, level 9 vs
  `compress/flate` level 9, every deflated entry of three real repacked
  archives; 7-Zip `-tzip -mx=9 -mm=Deflate` for scale):

  | Data | stdlib | klauspost | 7-Zip |
  |---|---|---|---|
  | Descent II, 672 MB (mostly the ISO) | 472.5 MB, 46s | 468.9 MB (-0.75%), 28s | 442.8 MB (-6.3%), 142s |
  | Betrayal at Krondor, 127 MB | 90.0 MB, 3.6s | 89.7 MB (-0.35%), 2.3s | |
  | Betrayal in Antara files, 68 MB | 17.06 MB, 4.2s | 17.06 MB (0%), 2.7s | |

  `klauspost`'s output never changed with write sizes (whole buffer,
  32 KiB, 4 KiB and random 1 B-100 KiB writes, on all 1302 entries), so
  the determinism caveat didn't show here. But it closes about a tenth
  of the gap to 7-Zip: not worth a dependency for size. Its ~40% speed
  gain is the only real argument for it. Closing the gap needs a
  multi-pass encoder, which none of the options above provide
  responsibly.

## Reference

A Bash predecessor, `dosz.sh`, implemented `audio`, `extract` and `pack`.
Behaviour worth preserving from it:

- Single-BIN CUE splitting drops INDEX 00 pregap audio; compensate with a
  `PREGAP` equal to INDEX 01 minus INDEX 00 so absolute track positions are
  unchanged. Doesn't apply to `internal/cue`: it reads each track directly
  from its resolved byte range rather than physically splitting the BIN, so
  there's no shared absolute addressing to preserve.
- Raw CD-DA in BIN files is 16-bit little-endian (`internal/cue` copies it
  unchanged; no byte-swap needed for WAV, which is also little-endian).
- Some ISO 9660 images have directory records that strict parsers reject;
  parse leniently (`internal/iso9660` skips a malformed record and keeps
  going rather than failing the whole read).
