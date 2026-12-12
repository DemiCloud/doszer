# Layout

Every package and top-level file, in detail. AGENTS.md has the short map.

```
cmd/doszer/          CLI entry point and command dispatch
internal/manifest/   DOSZ.TOML parsing, key checking, validation, init template
internal/build/      build pipeline (spec §6), archive-content validation (§11)
internal/zipw/       deterministic ZIP writer (spec §8)
internal/icon/       DOSZ.ICO (spec §6.8.4): ICO file or NE/PE icon group to ICO; ICO decoding (PNG, DIB) for the window
internal/config/     configuration layering (wiki "Configuration": [paths] roms/system/saves, [layout] (games in each ROM folder, or a subfolder per system: where builds go, what the window lists), [defaults], [build], [install.os], [install.templates]; keys dotted), portable mode, default directories (system, saves, ROMs - several) and RetroDECK's
internal/cue/        CUE parsing, track byte ranges, normalized track hash (§7.2)
internal/iso9660/    ISO 9660 reader, for [[extract]] (§5.7); Identity: Cork's media identity (label + folded file listing, sha256)
internal/corkinstall/ doszer replay: ISOs as an fs.FS, media identity check, cork-install Replay into a staged folder; vendors Cork's conformance vectors
internal/padmap/     [[input.pad]] (§5.9): PADMAP.DBP and DOS.YML encoding (§6.8.2, §6.8.3); decoding PADMAP.DBP as DOSBox Pure's mapper saves it, labels from DOS.YML (doszer pad)
internal/verify/     doszer verify: an archive against its manifest and spec §8/§11
internal/export/     doszer export: archives into a Layout's folders (Layouts: retrodeck - roms/<system>, ES-DE's names, found from retrodeck.json -, plain - one roms folder; a frontend is one more entry), parents beside, shell/OS image into bios (never replaced); or that layout into a new ZIP (WriteZip); --systems filter
internal/lint/       doszer lint: quality warnings verify doesn't give (icon, identified discs, boot OS new enough, .dosp)
internal/platform/   AUTORUN.INF/program icon suggestion for init; what a program needs (MZ/NE/PE headers, NE expected and PE subsystem versions), a game's programs together (installed over disc, helpers aside, DOS versions), source scanning incl. disc images; for info and init
internal/env/        doszer env: this machine's config files, system/save directories and where they came from, shells and images (fixed/dynamic), configured names, Redump datfiles, ffmpeg
internal/info/       doszer info: an archive's hashes, boot, parents, programs by platform (MZ/NE/PE headers), compression, discs; the hashes cached in the user cache, keyed by size, mtime and central directory (cache.go)
internal/runtime/    runtime manifests (spec §13): RUNTIME.TOML in a shell, <name>.runtime.toml beside an image; what it provides, tags to platform targets, Meets
internal/imports/    doszer imports: the DLLs and functions an archive's PE programs import (PE import and delay-import tables, read directly), totalled by DLL; a shell's exports and `MissingFrom` (lint's imports check)
internal/repack/     doszer repack: rebuild an archive from its own embedded manifest; doszer set: change boot settings in place (build.Refresh)
internal/prepare/    doszer prepare: game-ready copy of a Windows 3.x shell (RunExit) or Windows 9x image (STARTRUN.VBS, PRESSKEY, WAITEXE, Program Manager .GRP writer, line-preserving INI editor; registry presets imported in one hidden boot, registry.go)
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
internal/builtin/    programs embedded at build time, extracted to the user cache: the DOSBox Pure core (and SDL DLLs on Windows, `make core`), redumper (`make redumper`); guest programs, the same on every platform: RunExit, PRESSKEY, WAITEXE (`make guest`)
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
