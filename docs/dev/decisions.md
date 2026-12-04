# Resolved questions

Settled design questions and why. Read before proposing something that may already have been ruled out.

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
    contradict the "only ffmpeg" convention (conventions.md); that's a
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

- **The `.dosz` extension stays (2026-12-03).** Asked whether shells,
  OS images and the dospe runtime should get a different extension.
  Everything DOSBox Pure loads stays `.dosz`: it lists and routes
  content by extension, pairs a `.dosc` overlay by swapping the last
  letter (`drive_zip.cpp`, `zipDrive::MountWithDependencies`), and
  finds shells and OS images by scanning the system directory
  (`dosbox_pure_libretro.cpp`; `ReadAutoBoot` takes `S*`/`O*` paths
  with the extension omitted). Frontends (RetroArch, ES-DE, RetroDECK)
  also filter by extension per system, and RetroDECK is where archives
  run. Not yet checked in DOSBox Pure's source: whether the system-
  directory lookup itself requires `.dosz`. A shell or OS image is an
  ordinary `.dosz` whose manifest says `[boot] shell` or `os`;
  `system/dospe/dospe.dosz` is the same (a `DOSZ.TOML` and a `DOSPE/`
  folder), a ZIP with nothing marking it as a runtime.

- **Runtimes are identified by `RUNTIME.TOML`, not an extension
  (2026-12-03).** The name is the contract (see the runtimes design of
  2026-11-30): `RUNTIME.TOML`, never `DOSZ.TOML`, records its name and
  the platform tags it provides, as `prepare shell|os --provides`
  already writes for shells and OS images. dospe gets the same file.
  A new extension is for files DOSBox Pure never loads, as `.dosp`
  already is (spec §8). Revisit only if dospe gets a loader that
  can't run as a plain archive; then the spec needs a second archive
  type first.
