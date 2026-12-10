package prepare

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	stdimage "image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/fat"
	"github.com/DemiCloud/doszer/internal/libretro"
	"github.com/DemiCloud/doszer/internal/runtime"
)

// TestWin98Install is the headless probe of the Windows 98 SE unattended
// install recipe (specification §13.5, runtime.MSBatch and BootScripts).
// Skipped unless DOSZER_WIN98_ISO names a Windows 98 Second Edition CD
// image. DOSZER_WIN98_KEY is the product key (never written to the
// repository), DOSZER_WIN98_OUT the directory for the blank disk,
// screenshots (every DOSZER_WIN98_EVERY frames, default 600) and the core
// log, DOSZER_WIN98_MINUTES the real-time limit (default 60).
//
// It builds a blank partitioned, formatted fixed VHD with MSBATCH.INF on
// C:, boots the CD's El Torito floppy with the generated CONFIG.SYS and
// AUTOEXEC.BAT in its place, the CD and the VHD in the content, lets
// Setup run, and checks that C: then holds a Windows tree.
func TestWin98Install(t *testing.T) {
	iso := os.Getenv("DOSZER_WIN98_ISO")
	if iso == "" {
		t.Skip("DOSZER_WIN98_ISO not set")
	}
	out := os.Getenv("DOSZER_WIN98_OUT")
	if out == "" {
		out = t.TempDir()
	}
	key := os.Getenv("DOSZER_WIN98_KEY")
	if key == "" {
		key = "XXXXX-XXXXX-XXXXX-XXXXX-XXXXX"
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	floppy, err := elToritoImage(iso)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("DOSZER_WIN98_RAW") == "" { // RAW: the CD's own floppy, to see it boot
		if floppy, err = patchFloppy(floppy, "D"); err != nil {
			t.Fatal(err)
		}
	}
	inf, err := runtime.MSBatch(runtime.Params{ProductKey: key, UserName: "Alice", Organization: "Example",
		ComputerName: "EXAMPLE-PC", Workgroup: "WORKGROUP", TimeZone: "Greenwich"})
	if err != nil {
		t.Fatal(err)
	}
	vhdPath := filepath.Join(out, "C.vhd")
	if err := blankVHD(vhdPath, 400, map[string][]byte{"MSBATCH.INF": inf}); err != nil {
		t.Fatal(err)
	}

	content := filepath.Join(out, "install.zip")
	if err := writeInstallContent(content, iso, floppy, vhdPath); err != nil {
		t.Fatal(err)
	}

	core, sdlLibs, err := builtin.Extract()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDL_VIDEODRIVER", "dummy")
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	saves := filepath.Join(out, "saves")
	if err := os.MkdirAll(saves, 0o755); err != nil {
		t.Fatal(err)
	}
	coreLog, err := os.Create(filepath.Join(out, "core.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer coreLog.Close()
	every := envIntOr("DOSZER_WIN98_EVERY", 600)
	next := every
	closed := false
	err = libretro.Run(libretro.Config{Core: core, SDL: sdlLibs, Content: content, SystemDir: out, SaveDir: saves,
		Title: "win98 probe", Frames: envIntOr("DOSZER_WIN98_FRAMES", 1<<30), Hidden: true, Closed: &closed,
		Timeout: time.Duration(envIntOr("DOSZER_WIN98_MINUTES", 60)) * time.Minute,
		OnLog:   func(line string) { fmt.Fprintln(coreLog, line) },
		Options: map[string]string{"dosbox_pure_menu_time": "0", "dosbox_pure_bootos_ramdisk": "false"},
		OnFrame: func(frame int, pix []byte, w, h, pitch int) {
			if frame < next {
				return
			}
			next = frame + every
			if err := writeShot(filepath.Join(out, fmt.Sprintf("%07d.png", frame)), pix, w, h, pitch); err != nil {
				t.Error(err)
			}
		}})
	if a := (*libretro.Abort)(nil); errors.As(err, &a) {
		os.WriteFile(filepath.Join(out, "crash.txt"), []byte(a.Report()), 0o644)
		t.Fatal(a)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("core closed the session: %v", closed)

	// C: holds Windows.
	img, _, root, err := readImageTree(vhdPath)
	if err != nil {
		t.Fatal(err)
	}
	defer img.close()
	for _, p := range []string{"WINDOWS/WIN.COM", "WINDOWS/SYSTEM.DAT", "WINDOWS/EXPLORER.EXE"} {
		if lookup(root, p) == nil {
			t.Errorf("C: has no %s", p)
		}
	}
	if !closed {
		t.Error("Windows 98 Setup did not shut the session down in time")
	}
}

func envIntOr(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

// writeShot writes an XRGB8888 frame as a PNG.
func writeShot(path string, pix []byte, w, h, pitch int) error {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := pix[y*pitch+x*4:]
			img.SetRGBA(x, y, color.RGBA{R: p[2], G: p[1], B: p[0], A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// elToritoImage reads the floppy image of a CD's El Torito boot entry
// (a 1.2, 1.44 or 2.88 MB emulation entry).
func elToritoImage(isoPath string) ([]byte, error) {
	f, err := os.Open(isoPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	vd := make([]byte, 2048)
	if _, err := f.ReadAt(vd, 17*2048); err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(vd[7:], []byte("EL TORITO SPECIFICATION")) {
		return nil, errors.New("no El Torito boot record")
	}
	cat := make([]byte, 2048)
	if _, err := f.ReadAt(cat, int64(binary.LittleEndian.Uint32(vd[0x47:]))*2048); err != nil {
		return nil, err
	}
	e := cat[32:]
	size := map[byte]int{1: 1228800, 2: 1474560, 3: 2949120}[e[1]]
	if e[0] != 0x88 || size == 0 {
		return nil, fmt.Errorf("boot entry %#x media %d is not a bootable floppy emulation", e[0], e[1])
	}
	img := make([]byte, size)
	if _, err := f.ReadAt(img, int64(binary.LittleEndian.Uint32(e[8:]))*2048); err != nil {
		return nil, err
	}
	return img, nil
}

// patchFloppy replaces the boot floppy's CONFIG.SYS and AUTOEXEC.BAT with
// the generated ones.
func patchFloppy(img []byte, cdDrive string) ([]byte, error) {
	config, autoexec, err := runtime.BootScripts(cdDrive)
	if err != nil {
		return nil, err
	}
	// The CD's boot sector loads JO.SYS, its startup menu, which needs the
	// CD's boot catalog; load IO.SYS directly instead.
	if i := bytes.Index(img[:512], []byte("JO      SYS")); i >= 0 {
		img[i] = 'I'
	}
	disk := fileDisk(img)
	vol, err := fat.Open(disk)
	if err != nil {
		return nil, err
	}
	root, err := vol.Tree()
	if err != nil {
		return nil, err
	}
	when := time.Date(1999, 4, 23, 22, 22, 0, 0, time.UTC)
	// Read every file first: Write lays the tree out afresh over the disk.
	for _, n := range root.Children {
		if n.IsDir() || n.IsLabel() || n.Open == nil {
			continue
		}
		b, err := readNode(n)
		if err != nil {
			return nil, err
		}
		setContent(n, b)
	}
	for name, data := range map[string][]byte{"CONFIG.SYS": config, "AUTOEXEC.BAT": autoexec} {
		if _, err := addFile(root, name, data, when); err != nil {
			return nil, err
		}
	}
	if err := fat.Write(disk, vol.Layout(), root); err != nil {
		return nil, err
	}
	return img, nil
}

// blankVHD writes a fixed VHD of mb megabytes: an MBR with one active
// FAT16 partition, formatted, holding files at its root.
func blankVHD(path string, mb int, files map[string][]byte) error {
	const (
		start = 63
		spc   = 16
		fatSz = 200
		root  = 512
	)
	total := mb * 2048
	part := total - start
	if (part-1-root/16-2*fatSz)/spc > 65500 {
		return fmt.Errorf("%d MB does not fit FAT16 with 8 KB clusters", mb)
	}
	disk := make(fileDisk, total*512)
	le := binary.LittleEndian
	chs := func(lba int) [3]byte {
		c, rem := lba/(16*63), lba%(16*63)
		h, s := rem/63, rem%63+1
		if c > 1023 {
			c, h, s = 1023, 15, 63
		}
		return [3]byte{byte(h), byte(s | (c>>8)<<6), byte(c)}
	}
	m := disk[446:]
	m[0] = 0x80
	s, e := chs(start), chs(total-1)
	copy(m[1:], s[:])
	m[4] = 0x06
	copy(m[5:], e[:])
	le.PutUint32(m[8:], start)
	le.PutUint32(m[12:], uint32(part))
	disk[510], disk[511] = 0x55, 0xAA

	bs := disk[start*512:]
	bs[0], bs[1], bs[2] = 0xEB, 0x3C, 0x90
	copy(bs[3:], "MSWIN4.1")
	le.PutUint16(bs[11:], 512)
	bs[13] = spc
	le.PutUint16(bs[14:], 1)
	bs[16] = 2
	le.PutUint16(bs[17:], root)
	bs[21] = 0xF8
	le.PutUint16(bs[22:], fatSz)
	le.PutUint16(bs[24:], 63)
	le.PutUint16(bs[26:], 16)
	le.PutUint32(bs[28:], start)
	le.PutUint32(bs[32:], uint32(part))
	bs[36] = 0x80
	bs[38] = 0x29
	le.PutUint32(bs[39:], 0x20260101)
	copy(bs[43:], "NO NAME    FAT16   ")
	bs[510], bs[511] = 0x55, 0xAA

	vol, err := fat.Open(disk)
	if err != nil {
		return err
	}
	tree, err := vol.Tree()
	if err != nil {
		return err
	}
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, data := range files {
		if _, err := addFile(tree, name, data, when); err != nil {
			return err
		}
	}
	if err := fat.Write(disk, vol.Layout(), tree); err != nil {
		return err
	}

	// Fixed VHD footer (Virtual Hard Disk Image Format Specification 1.0).
	be := binary.BigEndian
	ft := make([]byte, 512)
	copy(ft, "conectix")
	be.PutUint32(ft[8:], 2)
	be.PutUint32(ft[12:], 0x00010000)
	be.PutUint64(ft[16:], 0xFFFFFFFFFFFFFFFF)
	copy(ft[28:], "dosz")
	be.PutUint32(ft[32:], 0x00010000)
	copy(ft[36:], "Wi2k")
	be.PutUint64(ft[40:], uint64(len(disk)))
	be.PutUint64(ft[48:], uint64(len(disk)))
	be.PutUint16(ft[56:], uint16(total/(16*63)))
	ft[58], ft[59] = 16, 63
	be.PutUint32(ft[60:], 2)
	copy(ft[68:], "doszer-probe-vhd")
	be.PutUint32(ft[64:], vhdChecksum(ft))
	return os.WriteFile(path, append([]byte(disk), ft...), 0o644)
}

func vhdChecksum(b []byte) uint32 {
	var sum uint32
	for i, c := range b {
		if i < 64 || i >= 68 {
			sum += uint32(c)
		}
	}
	return ^sum
}

// writeInstallContent writes the session's content: a stored ZIP holding
// the boot floppy, the CD, the disk and a DOS.YML that boots the floppy.
func writeInstallContent(path, iso string, floppy []byte, vhdPath string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name string, r io.Reader) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, r)
		return err
	}
	boot := "BOOT.IMG"
	if b := os.Getenv("DOSZER_WIN98_BOOT"); b != "" { // e.g. WIN98SE.ISO: boot the CD itself
		boot = b
	}
	if err := add("DOS.YML", bytes.NewReader([]byte("run_boot: "+boot+"\n"))); err != nil {
		return err
	}
	if err := add("BOOT.IMG", bytes.NewReader(floppy)); err != nil {
		return err
	}
	for _, p := range []struct{ name, file string }{{"WIN98SE.ISO", iso}, {"C.VHD", vhdPath}} {
		src, err := os.Open(p.file)
		if err != nil {
			return err
		}
		err = add(p.name, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return f.Close()
}
