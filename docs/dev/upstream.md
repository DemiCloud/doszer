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

## Our patches

`patches/dosbox-pure/*.patch` are applied by the Makefile after fetching the
pinned tag. Propose each upstream, or say why not. A patch may only add
build-time or debugging tools: nothing an archive depends on, so it behaves the
same in RetroArch's stock core.

| Patch | Purpose | Upstream |
|---|---|---|
| `0001-diagnostics.patch` | With option `diag=true` only: reboot logging and a ring of real-mode events dumped on reboot | not proposed (issue 7) |
| `0002-dynrec-diagnostics.patch` | Dynamic cores (dynrec and dyn_x86, the one on x86-64): ring of the last 16 blocks entered, a Windows crash report in the core log (guest CS:EIP, fault block state), options `diag_flush` (drop the cache after each TLB clear) and `diag_nolink` (no direct links), option `diag_ivt` (page-0 handler logging guest CS:EIP of writes below 0x400), guest debug port 0xE9 with `diag=true` | not proposed (issue 5, 7) |
| `0003-machine-info.patch` | Exported `doszer_machine`: CPU architecture, RAM pages and cycles the core is actually running; the player status bar shows them and flags a mismatch with the configuration | not proposed (no libretro API for machine values) |
