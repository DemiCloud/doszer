// Package builtin holds the programs embedded into doszer at build time:
// the DOSBox Pure libretro core for the built-in
// frontend (internal/libretro, `make core`), and redumper for `doszer
// dump` (`make redumper`). They're extracted to a cache directory named
// after their content on first use. Guest programs, run inside DOSBox Pure
// rather than on the host, are the same on every platform: RunExit for
// `doszer prepare shell` and PRESSKEY and WAITEXE for `doszer prepare os` (`make
// guest`), copied into what they write.
package builtin

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"

	"github.com/DemiCloud/DemiBase/bom"
)

// DOSBoxPureVersion is the DOSBox Pure release `make core` builds.
const DOSBoxPureVersion = "1.0-preview8"

// coreName is the core's file name on this platform.
func coreName() string { return coreNameFor(runtime.GOOS) }

func coreNameFor(goos string) string {
	switch goos {
	case "windows":
		return "dosbox_pure_libretro.dll"
	}
	return "dosbox_pure_libretro.so"
}

func files() (fs.FS, error) {
	sub, err := fs.Sub(embedded, "data/"+platform)
	if err != nil {
		return nil, err
	}
	return sub, nil
}

// Available reports whether this build embeds the core.
func Available() bool {
	f, err := files()
	if err != nil {
		return false
	}
	_, err = fs.Stat(f, coreName())
	return err == nil
}

// Extract writes the embedded core to the cache directory, if not already
// there, and returns its path.
func Extract() (core string, err error) {
	if !Available() {
		return "", errors.New("this doszer was built without the DOSBox Pure core (make core; there is none for this platform)")
	}
	dir, err := extract("dosbox-pure-"+DOSBoxPureVersion, []string{coreName()})
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, coreName()), nil
}

// RedumperVersion is the redumper release `make redumper` embeds.
const RedumperVersion = "b773"

// Redumper extracts the embedded redumper and returns its path: the
// Windows build when windows is set (on linux/amd64, for WSL, which can't
// reach optical drives itself), else this platform's.
func Redumper(windows bool) (string, error) {
	name := "redumper"
	if windows || runtime.GOOS == "windows" {
		name = "redumper.exe"
	}
	f, err := files()
	if err == nil {
		_, err = fs.Stat(f, name)
	}
	if err != nil {
		return "", errors.New("this doszer was built without redumper (make redumper)")
	}
	dir, err := extract("redumper-"+RedumperVersion, []string{name})
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// RunExitVersion is the RunExit release `make runexit` embeds.
const RunExitVersion = "v2.0"

//go:embed data/guest
var guest embed.FS

// RunExit returns the embedded RUNEXIT.EXE (a Windows 3.x program) and its
// licence text, which has to travel with it.
func RunExit() (exe, license []byte, err error) {
	exe, err = guest.ReadFile("data/guest/RUNEXIT.EXE")
	if err == nil {
		license, err = guest.ReadFile("data/guest/RUNEXIT-LICENSE")
	}
	if err != nil {
		return nil, nil, errors.New("this doszer was built without RunExit (make runexit)")
	}
	return exe, license, nil
}

// PresskeyVersion is the PRESSKEY release `make presskey` embeds.
const PresskeyVersion = "v1.0.0"

// Presskey returns the embedded PRESSKEY.EXE (a Windows 95+ program) and
// its licence text.
func Presskey() (exe, license []byte, err error) {
	exe, err = guest.ReadFile("data/guest/PRESSKEY.EXE")
	if err == nil {
		license, err = guest.ReadFile("data/guest/PRESSKEY-LICENSE")
	}
	if err != nil {
		return nil, nil, errors.New("this doszer was built without PRESSKEY (make presskey)")
	}
	return exe, license, nil
}

// WaitexeVersion is the WAITEXE release `make waitexe` embeds.
const WaitexeVersion = "v1.0.0"

// Waitexe returns the embedded WAITEXE.EXE (a Windows 95+ program) and
// its licence text.
func Waitexe() (exe, license []byte, err error) {
	exe, err = guest.ReadFile("data/guest/WAITEXE.EXE")
	if err == nil {
		license, err = guest.ReadFile("data/guest/WAITEXE-LICENSE")
	}
	if err != nil {
		return nil, nil, errors.New("this doszer was built without WAITEXE (make waitexe)")
	}
	return exe, license, nil
}

// extract writes the named embedded files to a cache directory named after
// prefix and their content, unless already there, and returns it.
func extract(prefix string, names []string) (string, error) {
	f, err := files()
	if err != nil {
		return "", err
	}
	names = append([]string(nil), names...)
	sort.Strings(names)
	sum := sha256.New()
	data := map[string][]byte{}
	for _, n := range names {
		b, err := fs.ReadFile(f, n)
		if err != nil {
			return "", fmt.Errorf("embedded %s: %w", n, err)
		}
		data[n] = b
		sum.Write([]byte(n))
		sum.Write(b)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "doszer", prefix+"-"+hex.EncodeToString(sum.Sum(nil))[:12])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for _, n := range names {
		p := filepath.Join(dir, path.Base(n))
		if fi, err := os.Stat(p); err == nil && fi.Size() == int64(len(data[n])) {
			continue
		}
		tmp, err := os.CreateTemp(dir, ".extract-*")
		if err != nil {
			return "", err
		}
		_, werr := tmp.Write(data[n])
		cerr := tmp.Close()
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Chmod(tmp.Name(), 0o755)
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), p)
		}
		if werr != nil {
			os.Remove(tmp.Name())
			return "", fmt.Errorf("extracting %s: %w", n, werr)
		}
	}
	return dir, nil
}

// Programs lists the programs doszer embeds, with their versions and
// source repositories; Missing is set for one this build doesn't carry.
func Programs() []bom.Component {
	f, _ := files()
	return ProgramsIn(runtime.GOOS, f)
}

// ProgramsIn is Programs for the platform goos, whose files (the core,
// redumper) are in dir: the build's data directory for it. A nil dir
// carries none of them. The guest programs are embedded on every platform.
func ProgramsIn(goos string, f fs.FS) []bom.Component {
	has := func(names ...string) bool {
		for _, n := range names {
			if f == nil {
				return false
			}
			if _, err := fs.Stat(f, n); err == nil {
				return true
			}
		}
		return false
	}
	progs := []bom.Component{
		{Name: "DOSBox Pure", Version: DOSBoxPureVersion, URL: "https://codeberg.org/schelling/dosbox-pure", Missing: !has(coreNameFor(goos))},
		{Name: "redumper", Version: RedumperVersion, URL: "https://github.com/superg/redumper", Missing: !has("redumper", "redumper.exe")},
	}
	_, _, rerr := RunExit()
	progs = append(progs, bom.Component{Name: "RunExit", Version: RunExitVersion, URL: "https://github.com/andshrew/RunExit", Missing: rerr != nil})
	_, _, perr := Presskey()
	progs = append(progs, bom.Component{Name: "PRESSKEY", Version: PresskeyVersion, URL: "https://github.com/DemiCloud/presskey", Missing: perr != nil})
	_, _, werr := Waitexe()
	progs = append(progs, bom.Component{Name: "WAITEXE", Version: WaitexeVersion, URL: "https://github.com/DemiCloud/waitexe", Missing: werr != nil})
	return progs
}
