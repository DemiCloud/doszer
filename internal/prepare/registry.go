package prepare

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/fat"
	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/libretro"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/status"
	"github.com/DemiCloud/doszer/internal/w9xreg"
	"github.com/DemiCloud/doszer/internal/zipw"
)

// BlackDesktop is the registry preset prepare os applies unless told not
// to: a black desktop without wallpaper or pattern, behind a game that
// runs in a window or changes the display mode. Windows 98 reads the
// desktop's colour from the registry, not WIN.INI's [colors].
const BlackDesktop = `REGEDIT4

[HKEY_CURRENT_USER\Control Panel\Colors]
"Background"="0 0 0"

[HKEY_CURRENT_USER\Control Panel\Desktop]
"Wallpaper"="(None)"
"Pattern"="(None)"
"TileWallpaper"="0"
`

// RegFile is a REGEDIT4 file prepare os imports.
type RegFile struct {
	Name string // shown in the report: a file's name, or the preset's
	Data []byte
}

// regHives are where a .REG file's root keys are kept in a Windows 9x
// image without user profiles: HKEY_CURRENT_USER is USER.DAT's .DEFAULT,
// HKEY_CLASSES_ROOT is HKEY_LOCAL_MACHINE\Software\Classes.
var regHives = map[string]struct{ file, prefix string }{
	"HKEY_LOCAL_MACHINE":  {"WINDOWS/SYSTEM.DAT", ""},
	"HKEY_CLASSES_ROOT":   {"WINDOWS/SYSTEM.DAT", `Software\Classes\`},
	"HKEY_CURRENT_USER":   {"WINDOWS/USER.DAT", `.DEFAULT\`},
	"HKEY_USERS":          {"WINDOWS/USER.DAT", ""},
	"HKEY_CURRENT_CONFIG": {"WINDOWS/SYSTEM.DAT", `Config\0001\`},
}

// regValues parses the .REG files and returns their values, refusing a
// root key regHives doesn't place.
func regValues(regs []RegFile) ([]regValue, error) {
	var out []regValue
	for _, r := range regs {
		groups, err := w9xreg.ParseReg(r.Data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Name, err)
		}
		for _, g := range groups {
			if _, ok := regHives[g.Root]; !ok {
				return nil, fmt.Errorf("%s: unknown root key %s", r.Name, g.Root)
			}
			for _, e := range g.Entries {
				if e.Value != nil {
					out = append(out, regValue{g.Root, e.Key, e.Value})
				}
			}
		}
	}
	return out, nil
}

type regValue struct {
	root, key string
	value     *w9xreg.Value
}

func (v regValue) String() string {
	name := v.value.Name
	if name == "" {
		name = "(Default)"
	}
	return v.root + `\` + v.key + ` ` + name
}

// regTimeLimit is how long the registry boot may take, in real time. It
// runs as fast as the host allows: Windows 98 booted, imported and shut
// down in 3 seconds from a local disk, under a minute through WSL's
// slower access to a Windows drive. A frame count is no limit: DOSBox
// Pure emulates on its own thread, so frames waiting on a slow disk
// pass with little emulated (a 5-minute frame budget ran out there).
const regTimeLimit = 10 * time.Minute

// regSessionOptions are the core options of the registry boot: C: writes
// go into the image ("Keep", the bootos_ramdisk default, which opens it
// writable: dosbox_pure_run.h, RunBoot, MountOSIMG), D:'s free space as
// every doszer session has it, and no start menu, so the core closes
// when Windows powers off (dosbox_pure_libretro.cpp, DBP_OnBIOSPoweroff).
var regSessionOptions = map[string]string{
	"dosbox_pure_bootos_ramdisk":    "false",
	"dosbox_pure_bootos_dfreespace": "1024",
	"dosbox_pure_menu_time":         "0",
}

// bootRegistry is regBoot; tests stand in for DOSBox Pure.
var bootRegistry = regBoot

// regBoot boots the image at img, which must be a prepared one (its
// STARTRUN.VBS runs D:\WINDOWS.BAT and then shuts down), once, without a
// window, with content whose WINDOWS.BAT imports each .REG file with
// REGEDIT /S. Windows writes the registry back to USER.DAT and SYSTEM.DAT
// as it shuts down.
func regBoot(img string, regs []RegFile) error {
	core, sdlLibs, err := builtin.Extract()
	if err != nil {
		return err
	}
	// Outside the system directory, which DOSBox Pure scans.
	dir, err := os.MkdirTemp(filepath.Dir(filepath.Dir(img)), ".doszer-registry-")
	if err != nil {
		return err
	}
	defer interrupt.Remove(dir)()
	defer os.RemoveAll(dir)

	type file struct {
		name string
		data []byte
	}
	bat := "@ECHO OFF\r\n"
	var files []file
	for i, r := range regs {
		name := fmt.Sprintf("PRESET%d.REG", i+1)
		bat += `START /W C:\WINDOWS\REGEDIT.EXE /S D:\` + name + "\r\n"
		files = append(files, file{name, crlf(r.Data)})
	}
	stem := strings.TrimSuffix(filepath.Base(img), filepath.Ext(img))
	files = append(files,
		file{"AUTOBOOT.DBP", build.BuildAutoboot(&manifest.Boot{OS: stem})},
		file{"WINDOWS.BAT", []byte(bat)})

	content := filepath.Join(dir, "doszer-registry.dosz")
	f, err := os.Create(content)
	if err != nil {
		return err
	}
	zw := zipw.New(f)
	for _, fl := range files {
		if err := zw.Add(fl.name, bytes.NewReader(fl.data), true, generatedDate); err != nil {
			f.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	saves := filepath.Join(dir, "saves")
	if err := os.Mkdir(saves, 0o755); err != nil {
		return err
	}

	status.Step("Booting the image to import the registry settings")
	closed := false
	err = libretro.Run(libretro.Config{
		Core:      core,
		SDL:       sdlLibs,
		Content:   content,
		SystemDir: filepath.Dir(img),
		SaveDir:   saves,
		Options:   regSessionOptions,
		Title:     "doszer (preparing " + stem + ")",
		Frames:    math.MaxInt32, // unpaced; Timeout limits it
		Timeout:   regTimeLimit,
		Hidden:    true,
		Closed:    &closed,
	})
	if err != nil {
		return err
	}
	if !closed {
		return fmt.Errorf("Windows didn't shut down within %v of importing the registry settings (--no-reg skips them)", regTimeLimit)
	}
	return nil
}

// checkRegistry reports the values the image's registry (root, its C:)
// doesn't hold as want has them.
func checkRegistry(root *fat.Node, want []regValue) error {
	hives := map[string]*w9xreg.Key{}
	var missing []string
	for _, v := range want {
		h := regHives[v.root]
		k, ok := hives[h.file]
		if !ok {
			n := lookup(root, h.file)
			if n == nil {
				return fmt.Errorf("no %s", strings.ReplaceAll(h.file, "/", `\`))
			}
			b, err := readNode(n)
			if err != nil {
				return err
			}
			if k, err = w9xreg.Parse(b); err != nil {
				return fmt.Errorf("%s: %w", strings.ReplaceAll(h.file, "/", `\`), err)
			}
			hives[h.file] = k
		}
		got := k.Lookup(h.prefix+v.key, v.value.Name)
		if got == nil || !sameValue(got, v.value) {
			missing = append(missing, v.String())
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the registry doesn't hold what was imported (user profiles keep HKEY_CURRENT_USER elsewhere): %s", strings.Join(missing, "; "))
	}
	return nil
}

// readImageTree opens the image at p and reads its file system.
func readImageTree(p string) (*image, *fat.FS, *fat.Node, error) {
	img, err := openImage(p)
	if err != nil {
		return nil, nil, nil, err
	}
	vol, err := fat.Open(img.disk)
	if err != nil {
		img.close()
		return nil, nil, nil, fmt.Errorf("%s: %w", p, err)
	}
	root, err := vol.Tree()
	if err != nil {
		img.close()
		return nil, nil, nil, fmt.Errorf("%s: %w", p, err)
	}
	return img, vol, root, nil
}

// sameValue reports whether a value read from the registry is the one a
// .REG file sets: a string's terminating NUL, which Windows 98 doesn't
// always store, aside.
func sameValue(got, want *w9xreg.Value) bool {
	if got.Type != want.Type {
		return false
	}
	if want.Type == w9xreg.TypeSZ || want.Type == w9xreg.TypeExpandSZ {
		return bytes.Equal(bytes.TrimSuffix(got.Data, []byte{0}), bytes.TrimSuffix(want.Data, []byte{0}))
	}
	return bytes.Equal(got.Data, want.Data)
}
