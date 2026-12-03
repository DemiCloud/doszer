# Conventions

The full conventions with their reasons. AGENTS.md lists the rules; this file explains them.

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
  means re-checking docs/dev/dosbox-pure.md against the new source.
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
  shell` (16-bit, Windows 3.x) and PRESSKEY and WAITEXE for `prepare os`
  (32-bit, Windows 95+; no place in a 3.x shell), each official release binary
  and licence pinned by tag and SHA-256 (`RUNEXIT_REF`/`PRESSKEY_REF`/`WAITEXE_REF`;
  the `*Version` constants must match).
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
  further (see docs/dev/decisions.md) and found no responsible option yet.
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
