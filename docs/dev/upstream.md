# Upstream issues for DOSBox Pure

Problems found in DOSBox Pure (pinned: `DBP_REF` in the Makefile; upstream is
`codeberg.org/schelling/dosbox-pure`) that we should report or propose.
Mark an entry **filed** with the issue link once submitted; drop it once fixed
in a release we pin. Evidence lives in `docs/dev/dosbox-pure.md`.

| # | Issue | Kind | Status |
|---|---|---|---|
| 1 | Dynamic (thin-provisioned) VHDs lose writes under `bootos_ramdisk=diff` | bug | to file |
| 2 | Read-only dynamic VHD: `SeeBlock` toggles the block's "seen" flag with `^=` once per sector that has a clear bit and non-zero bytes, so two such sectors set it again | bug (corner case) | to file |
| 3 | Differencing VHDs unsupported (a parent name is rejected) | feature | to file |
| 4 | No long-name API for DOS sessions: guests can't read or create long file names | feature | to file |
| 5 | Dynrec core crash: native 0xC000001D with bytes `DE DE DE C0` in the code cache, always the same (from Cork) | bug | needs a reproducer |
| 6 | `diff` keeps Windows' unclean-shutdown marker, so every later boot offers Safe Mode | behaviour | to file as a suggestion |
| 7 | Diagnostics hooks in the core (opt-in): log reboots (BIOS, keyboard controller, APM) with registers, and an opt-in ring of real-mode events dumped on reboot; ideally a crash report with the guest CS:EIP and block | feature | to propose, from our patch |
| 8 | dyn_x86 core segfault: `decode_fetchb` dereferences a null `decode.page.code` when a block crosses a page, in a Windows 98 install of a large game | bug | needs a reproducer |

## Details

1. **Lost writes on dynamic VHD.** `imageDisk::Write_AbsoluteSector`
   (`src/ints/bios_disk.cpp`) compares a written sector with the image *file's*
   bytes at `sector*512` instead of the VHD's sector to decide whether it
   changed. A match (typically zeros over a hole) is not saved, or frees a
   saved sector, so it reads back as the old content. Fixed VHDs and raw
   images are unaffected. Seen live: files lost their zero-padded last
   sectors and directory/FAT sectors were corrupted. doszer refuses dynamic
   VHDs for `install` meanwhile. Fix: compare against the sector the VHD
   returns (through `sparseVhd`).
2. **Read-only dynamic VHD, "seen" flag.** Reading zeros for a sector whose
   bitmap bit is clear is correct (VHD spec), and writable images are
   normalised (bits set, garbage zeroed). But in `sparseVhd::SeeBlock`
   (`src/ints/bios_disk.cpp`) a read-only open does
   `seen_blocks[...] ^= bit` for each clear-bit sector holding non-zero bytes:
   with two of them the flag is set again, the block counts as confirmed, and
   `ReadSector` returns the file bytes for them instead of zeros. Fix: clear
   the bit (`&= ~`) instead of toggling. Needs a crafted image to reproduce;
   found by reading the source, not seen live.
3. **Differencing VHDs.** `sparseVhd::Init` rejects a parent name. Needed for
   thin base images shared by several games.
4. **Long names.** Only 8.3 names reach DOS programs; long names appear only
   as `~N` aliases on the synthesized D: disk. Cork works around it with a
   hashed 8.3 name map (`C:\CORK\NAMES.MAP`); LFN support (INT 21h AX=71xx)
   in DOS sessions would remove the workaround.
5. **Dynrec crash.** A guest session ends in a native fault with the same four
   bytes in the dynrec code cache each time. Needs the guest CS:EIP and
   recent block history at the crash (the diagnostics patch, once it can
   look a block up), then a minimal reproducer. The earlier BIOS-reboot
   symptom was a corrupted interrupt vector table on Cork's side, not
   upstream.
6. **Unclean-shutdown marker.** Accumulates under `diff`, so a session closed
   while Windows ran makes every later boot offer Safe Mode. Suggest a way to
   drop or reset it.

8. **dyn_x86 null code page.** On x86-64 a Windows 98 install of a large
   disc (~550 MB, during the copy) dies with SIGSEGV in the core's emulation
   thread: `decode_fetchb` (`src/cpu/core_dyn_x86/decoder.h:128`) calls
   `decode.page.code->AddCrossBlock(...)` with `decode.page.code` null, from
   `CreateCacheBlock` (start 0x7FC2xxxx, max_opcodes 30) in
   `CPU_Core_Dyn_X86_Run`. Seen about 90 s in, only when the install target
   was empty (runs with the files already present passed), and not on every
   run (one `-g` build run passed, two crashed), so it is timing-dependent.
   `bootos_forcenormal=true` avoids it but the interpreter is too slow for a
   550 MB install (about 15 MB in 4 minutes). Probable cause, from reading the
   source: `decode_fetchb` ignores the result of `MakeCodePage`, which leaves
   `decode.page.code` null ("Can't run code in this page!", "Can't find
   physpage") or leaves it stale (page fault) when the next page can't hold
   code; the other callers handle that. The gdb backtrace came from an
   unstripped build of the pinned tag.

   **Permanent fix upstream.** In `decode_fetchb`, check the result of
   `MakeCodePage(fetchaddr, decode.page.code)`: `true` is a page fault, and a
   null handler means the page can't hold code (the main loop in
   `CPU_Core_Dyn_X86_Run` already handles both: it raises the exception or
   falls back to `CPU_Core_Normal_Run`). The decoder can't `goto` out of a
   fetch, so the clean fix is to end the block at the page boundary before
   fetching across it: have the fetch helpers report failure, emit
   `gen_return(BR_Normal)` with EIP at the boundary (like `core_close_block`),
   and let the next dispatch fault or run the interpreter for that page. Our
   patch 0005 is the minimal form: it decodes across the boundary anyway, with
   a throwaway write map and no invalidation map for the second page, so
   self-modifying code there is not detected and the second block is not
   freed with its page (it is freed with the first block). Upstream should not
   copy that.

## Our patches

`patches/dosbox-pure/*.patch` are applied by the Makefile after fetching the
pinned tag. Propose each upstream, or say why not. A patch may only add
build-time or debugging tools: nothing an archive depends on, so it behaves the
same in RetroArch's stock core. **Bent once, for 0005**: a crash fix, carried
because unattended installs of large games die without it; drop it as soon as
upstream fixes issue 8.

| Patch | Purpose | Upstream |
|---|---|---|
| `0001-diagnostics.patch` | With option `diag=true` only: reboot logging and a ring of real-mode events dumped on reboot | not proposed (issue 7) |
| `0002-dynrec-diagnostics.patch` | Dynamic cores (dynrec and dyn_x86, the one on x86-64): ring of the last 16 blocks entered, a Windows crash report in the core log (guest CS:EIP, fault block state), options `diag_flush` (drop the cache after each TLB clear) and `diag_nolink` (no direct links), option `diag_ivt` (page-0 handler logging guest CS:EIP of writes below 0x400), guest debug port 0xE9 with `diag=true` | not proposed (issue 5, 7) |
| `0003-machine-info.patch` | Exported `doszer_machine`: CPU architecture, RAM pages and cycles the core is actually running; the player status bar shows them and flags a mismatch with the configuration | not proposed (no libretro API for machine values) |
| `0005-dynx86-page-cross.patch` | Crash fix (issue 8): `decode_fetchb` no longer dereferences a null code page when a block crosses into a page that can't hold code | not proposed yet (issue 8) |
