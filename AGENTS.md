# AGENTS.md

Guidance for AI coding agents working in this repository.

## Project

`doszer` builds `.dosz` archives for DOSBox Pure from `DOSZ.TOML` manifests.
It is the reference implementation of the DOSZ Manifest Specification in
`spec/MANIFEST.md`. The specification, not this code, defines the format.

## Ground rules

- **The specification is normative.** Change `spec/MANIFEST.md` first, then the
  code. Keep it implementation-neutral: no doszer flags, config or workflows;
  RFC 2119/8174 keywords. Implementation detail goes in the wiki.
- **README is the front page**: pitch, screenshots, one line per user-visible
  feature, quick start, requirements, building, credits, links. Update it when
  a feature lands. Usage and how doszer decides go in the GitHub wiki, cloned
  to `.wiki/` (gitignored, its own repo; commit and push there), written for
  technical users. Regenerate `Commands.md` with
  `.wiki/tools/commands.sh build/doszer` when help output changes.
- **Verify DOSBox Pure behaviour against its source**, not tutorials or forums.
  Cite the file and function in commits or comments.
- **Documentation stays generic**: placeholders (`/path/to/system`,
  `Example Game`, `example.com`), never real names, home paths or hostnames.

## Commands

`make build` (local binary), `make vet`, `make test`, `make help` (all targets).
Code must pass `gofmt`, `go vet`, `go test ./...`. Go 1.24+.

## Layout

```
cmd/doszer/        CLI entry, command dispatch, help text
spec/MANIFEST.md   the specification (normative)
internal/manifest  DOSZ.TOML parsing and validation
internal/build     build pipeline (spec §6, §11); zipw: deterministic ZIP (§8)
internal/flow      commands that make an archive, shared by make and the window
internal/gui       the SDL window; libretro, sdl, gamepad: the built-in player
internal/builtin   embedded core, SDL, redumper, guest programs (make core/redumper/guest)
internal/runlog    run logs, transcripts, Decide; all output goes through it
internal/...       one package per command or format (cue, iso9660, fat, vhd, ...)
examples/          example manifests (checked by TestExamples)
```

Every package in detail: `docs/dev/layout.md`.

## Rules

- Standard library first; add a dependency only when it is the simplest good
  solution. Releases cross-compile with `CGO_ENABLED=0` (purego, no cgo).
- Only external program: `ffmpeg`, run with `-fflags +bitexact -flags +bitexact`.
- Builds are reproducible: same input, same bytes (no dates, CPU-count
  independent compression). Repack reproduces an archive byte for byte.
- Output goes through `runlog.Stdout`/`Stderr`, never `fmt.Printf`/`os.Stdout`.
  Choices doszer makes go through `runlog.Decide` with a reason and become
  explicit flags in the window's command lines.
- Errors: wrap with context, return to `main` (prints
  `[YYYY-MM-DD HH:MM:SS] ERROR: <message>`, exit 1). Validation reports every
  error together (`errors.Join`).
- Commands: one `pflag.FlagSet` each, GNU-style, patterns in `cmd/doszer/main.go`;
  every command takes `--format`. Help is hand-written, man-page brief.
- Every config setting is also a flag. Precedence: flags, `DOSZ.TOML`,
  `config.toml` (portable or `$XDG_CONFIG_HOME/doszer/`), defaults; never cwd's.
- No data written until configured (`config.Configured`); caches are fine.
- `install`/`run` use only the built-in frontend. The only other frontend
  config read is RetroDECK's `retrodeck.json`, read-only, as a last fallback.
- **Input is hostile**: check header sizes against the file and a cap before
  allocating, walk directories with a visited set, never join untrusted names
  onto host paths unchecked, verify CRCs, remove partial output on failure.
- Window: shows what an archive holds or helps test it; no outside library
  data. Text terse like help output; nothing moves when the user clicks.
- Tests are table-driven; build fixtures programmatically; no binary game data.
- Commit each finished change (with spec, tests, docs) once `make vet` and
  `make test` pass, without being asked. One commit per change on `main`:
  subject says what, body says why.

## Read when relevant

| When | Read |
|---|---|
| Changing code: the reasons behind the rules above | `docs/dev/conventions.md` |
| Touching DOSBox Pure behaviour, upgrading the core | `docs/dev/dosbox-pure.md` |
| Working on `internal/libretro`, the player | `docs/dev/libretro.md` |
| Reporting to DOSBox Pure, or carrying a core patch | `docs/dev/upstream.md` |
| Proposing a feature or approach | `docs/dev/decisions.md` (may be ruled out) |
| CUE/ISO edge cases from the Bash predecessor | `docs/dev/history.md` |
| Current status and next steps (local, uncommitted) | `.scratch/` |

Status, next steps and session notes go in `.scratch/`, never in this file.
