package install

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/builtin"
	"github.com/DemiCloud/doszer/internal/inputscript"
	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/status"
	"github.com/DemiCloud/doszer/internal/vdisk"
	"github.com/DemiCloud/doszer/internal/zipw"
)

// Session is one install run's temporary content.
type Session struct {
	unregister func()
	keep       bool     // KeepContent: Close leaves Dir
	regs       []string // the parent chain's registry files, imported before the first step

	HasParent bool // the content has a parent: the installer must not change its files

	Name    string // content name: also the prefix of every save file the run creates
	Content string // the temporary .dosz
	Dir     string // directory holding it, removed by Close
	Model   manifest.Model
	OS      string // OS image path for the OS image model (boot.os)
	Skipped []string
	Title   string // window title
	System  string // what boots, for the window's status bar: a shell or OS image name, else "DOS"

	// AllowDrop lets a file dropped on the window end the session, its
	// path left in Dropped (PlayRuntime runs it).
	AllowDrop bool
	Dropped   string

	// CoreOptions are the DOSBox Pure core options the session sets over
	// the core's defaults (coreOptions).
	CoreOptions map[string]string

	// State is a save state to resume from (libretro.Config.State).
	State string

	// Timeout, if set, makes the session unattended (spec §5.14): it runs
	// hidden, unpaced, and fails if the guest hasn't ended it by itself
	// within Timeout of real time.
	Timeout time.Duration

	// Script is install.input, when it uses the mouse: the host types
	// and clicks it itself (libretro.Config.Script), as the core's
	// run_input has no mouse command.
	Script []inputscript.Step

	// EndOnInput ends the session when Script is done (install.end_on_input).
	EndOnInput bool
}

// coreOptions are the core options an install session runs with:
// specification §12's, except that C: changes are kept: "Save Difference
// Per Content" keeps an OS image untouched and puts them in
// <name>-CDRIVE.sav, for --drive c (a fresh content name each session, so
// nothing accumulates). The D: free space is pinned because it seeds the
// D: save's hash. A start menu time
// of 0 skips the menu and closes DOSBox Pure when the game it started
// ends - e.g. when Windows shuts down after the game - which the libretro
// core does only for menu_time 0-98 (dosbox_pure_libretro.cpp, retro_run,
// DBPSTATE_EXITED).
var coreOptions = map[string]string{
	"dosbox_pure_bootos_ramdisk":    "diff",
	"dosbox_pure_bootos_dfreespace": "1024",
	"dosbox_pure_menu_time":         "0",
}

// playOptions are the core options Play runs an archive with:
// specification §12's. "Discard" opens the OS image read-only and keeps
// C: changes in memory for the session only, so every boot starts from
// the image as it is - no accumulated state, no unclean-shutdown marker
// from a session closed while Windows ran (dosbox_pure_run.h, RunBoot:
// MountOSIMG with needwritable false). It stores every write, so a
// dynamic VHD is safe (bios_disk.cpp, imageDisk::Write_AbsoluteSector,
// discard), unlike under diff (checkDiffSafe).
var playOptions = map[string]string{
	"dosbox_pure_bootos_ramdisk":    "true",
	"dosbox_pure_bootos_dfreespace": "1024",
	"dosbox_pure_menu_time":         "0",
}

// installBat is the batch file that runs install.exec under the plain model.
const installBat = "DOSZINST.BAT"

// sessionExcluded are source files left out of the session's content:
// the manifest, and files that would change how the session starts
// (DOSBOX.BAT bypasses AUTOBOOT.DBP).
var sessionExcluded = []string{manifest.FileName, "AUTOBOOT.DBP", "DOSBOX.BAT"}

// Prepare writes a session's content: every file in source, stored
// uncompressed for speed, plus an AUTOBOOT.DBP that boots the manifest's
// OS image or shell (the plain model starts at DOSBox Pure's start menu,
// to run the installer from).
func Prepare(source string, m *manifest.Manifest, parent string) (*Session, error) {
	status.Step("Packing the source for the session")
	abs, err := filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	// Beside the source, so DOSBox Pure can reach it wherever the source
	// is reachable (e.g. a Windows drive under WSL).
	dir, err := os.MkdirTemp(filepath.Dir(abs), ".doszer-install-")
	if err != nil {
		return nil, err
	}
	var id [4]byte
	rand.Read(id[:])
	s := &Session{
		unregister:  interrupt.Remove(dir),
		Name:        "doszer-install-" + hex.EncodeToString(id[:]),
		Dir:         dir,
		Model:       m.Model(),
		OS:          m.Boot.OS,
		Title:       "Doszer (installing " + m.Name + ")",
		CoreOptions: coreOptions,
	}
	s.Content = filepath.Join(dir, s.Name+".dosz")
	if parent != "" {
		// Beside the content, where DOSBox Pure resolves its parent marker.
		if s.regs, err = stageParent(dir, parent, m.Boot.Parent); err != nil {
			s.Close()
			return nil, err
		}
		s.HasParent = true
	}
	if m.Install != nil {
		s.Timeout = m.Install.Limit()
		if steps, err := manifest.InstallInput(m.Install.Input); err == nil && inputscript.HasMouse(steps) {
			s.Script = steps
			s.EndOnInput = m.Install.EndOnInput
		}
		s.Title = "Doszer (installing " + m.Name + " unattended)"
	}
	if err := s.writeContent(abs, m); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Session) writeContent(source string, m *manifest.Manifest) error {
	f, err := os.Create(s.Content)
	if err != nil {
		return err
	}
	zw := zipw.New(f)

	excluded := sessionExcluded
	if m.Install != nil {
		// An unattended session writes these itself (writeUnattended).
		excluded = append(append([]string{}, excluded...), "DOS.YML", installBat)
		if s.Model != manifest.ModelPlain {
			excluded = append(excluded, "WINDOWS.BAT")
		}
	}
	var paths []string
	err = filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(source, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, x := range excluded {
			if strings.EqualFold(rel, x) {
				if x != manifest.FileName {
					s.Skipped = append(s.Skipped, rel)
				}
				return nil
			}
		}
		paths = append(paths, rel)
		return nil
	})
	if err == nil {
		for _, rel := range paths {
			if err = addFile(zw, source, rel); err != nil {
				break
			}
		}
	}
	if err == nil {
		switch s.Model {
		case manifest.ModelOS:
			err = addData(zw, "AUTOBOOT.DBP", build.BuildAutoboot(&manifest.Boot{OS: m.Boot.OS}))
		case manifest.ModelShell:
			err = addData(zw, "AUTOBOOT.DBP", build.BuildAutoboot(&manifest.Boot{Shell: m.Boot.Shell}))
		default:
			if m.Install != nil {
				// AUTOBOOT.DBP's program is kept only if it exists when the
				// file is read, and a disc image on D: is mounted after that
				// (dosbox_pure_run.h, ReadAutoBoot: DOS_FileExists;
				// dosbox_pure_libretro.cpp, retro_load_game: PostInitFirstTime
				// before DBP_Mount), so install.exec on a disc is run by a
				// batch file on C:. Without AUTOBOOT.DBP the core would wait
				// for a key when the program ends instead of closing
				// (dosbox_pure_osd.h, PUREMENU -FINISH: autoboot.use).
				err = addData(zw, installBat, []byte("@ECHO OFF\r\n"+plainRuns(m.Install)+"EXIT\r\n"))
				if err == nil {
					err = addData(zw, "AUTOBOOT.DBP", build.BuildAutoboot(&manifest.Boot{Exec: `C:\` + installBat}))
				}
			}
		}
	}
	if err == nil && s.HasParent {
		err = addData(zw, m.Boot.Parent+".parent", nil)
	}
	if err == nil && m.Install != nil {
		err = writeUnattended(zw, source, m, s.regs)
	}
	if err == nil {
		err = zw.Close()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// writeUnattended adds what makes the session run [install] by itself
// (spec §5.14): a DOS.YML whose run_input types install.input over the
// source's own DOS.YML lines, and, under the shell and OS image models,
// the WINDOWS.BAT that runs install.exec (§12).
func writeUnattended(zw *zipw.Writer, source string, m *manifest.Manifest, regs []string) error {
	im := *m
	im.Boot.Input = m.Install.Input
	if steps, err := manifest.InstallInput(m.Install.Input); err == nil && inputscript.HasMouse(steps) {
		im.Boot.Input = "" // the host types it (Session.Script)
	}
	var existing []byte
	if b, err := os.ReadFile(filepath.Join(source, "DOS.YML")); err == nil {
		existing = b
	}
	if data := build.BuildDOSYML(&im, existing); data != nil {
		if err := addData(zw, "DOS.YML", data); err != nil {
			return err
		}
	}
	if m.Model() != manifest.ModelPlain {
		bat := "@ECHO OFF\r\n" + importRegs(regs)
		for i, st := range m.Install.Steps() {
			bat += waitForProgram(i, st, m.Model() == manifest.ModelOS)
			// START /W: a batch file doesn't wait for a Windows program, and
			// the guest would shut down under a running installer (§12).
			run := "START /W " + st.Exec
			if m.Model() == manifest.ModelOS {
				// Windows 98 shows no window of a program START ran straight
				// from the hidden WINDOWS.BAT (InstallShield's SETUP.EXE: a
				// black screen and an hourglass, probe 2026-12-14); one from
				// a visible DOS box's START does.
				run = "START /W COMMAND.COM /C " + run
			}
			bat += run + " >NUL\r\n"
			if w := st.WaitFor; w != "" {
				// A stub that started the real installer has ended: wait for
				// that process (up to 60 s to appear, then until it ends).
				// From the session's own D: drive, not C:\WINDOWS: an image
				// prepared before WAITEXE existed lacks it, and START of a
				// missing program returns at once (probe 2026-12-15).
				exe, _, err := builtin.Waitexe()
				if err != nil {
					return err
				}
				if err := addData(zw, "WAITEXE.EXE", exe); err != nil {
					return err
				}
				bat += `START /W D:\WAITEXE.EXE /W 60 ` + w + "\r\n"
			}
		}
		if m.Model() == manifest.ModelOS {
			// Windows 98 doesn't finish a plain shutdown after some
			// installers (Recoil's InstallShield: the guest never closes,
			// though the install is complete and no installer process is
			// left, probes 2026-12-14); a forced one does. The STARTRUN.VBS
			// shutdown after this batch file is then never reached.
			bat += `START /W C:\WINDOWS\RUNDLL32.EXE SHELL32.DLL,SHExitWindowsEx 5` + "\r\n"
		}
		return addData(zw, "WINDOWS.BAT", []byte(bat))
	}
	return nil
}

// readyFlag is the file waitForProgram leaves on C: while a step waits.
const readyFlag = "DZRDY.TMP"

// waitForProgram is the batch lines that hold step i (from 0) until the
// program its exec names (or its ready file) exists: a later installer may be on a disc the
// input has yet to put in the drive (spec §5.14, (disc:N)).
func waitForProgram(i int, st manifest.InstallStep, fresh bool) string {
	if i == 0 {
		return ""
	}
	prog := st.Ready
	if prog == "" {
		prog, _, _ = strings.Cut(st.Exec, " ")
	}
	if fresh {
		// Windows 98's DOS box keeps the drive as it was when the batch
		// began: a disc put in since goes unseen (probe 2026-12-17). A new
		// DOS box looks, and leaves a flag file the batch can see.
		return fmt.Sprintf(":W%d\r\nSTART /W COMMAND.COM /C IF EXIST %s ECHO.>C:\\%s\r\nIF EXIST C:\\%s GOTO R%d\r\nGOTO W%d\r\n:R%d\r\nDEL C:\\%s\r\n", i, prog, readyFlag, readyFlag, i, i, i, readyFlag)
	}
	return fmt.Sprintf(":W%d\r\nIF EXIST %s GOTO R%d\r\nGOTO W%d\r\n:R%d\r\n", i, prog, i, i, i)
}

// plainRuns is the batch lines that run every installer under the plain model.
func plainRuns(in *manifest.Install) string {
	var b strings.Builder
	for i, st := range in.Steps() {
		b.WriteString(waitForProgram(i, st, false))
		b.WriteString(st.Exec + "\r\n")
	}
	return b.String()
}

func addFile(zw *zipw.Writer, source, rel string) error {
	p := filepath.Join(source, filepath.FromSlash(rel))
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return zw.Add(rel, f, true, info.ModTime())
}

func addData(zw *zipw.Writer, name string, data []byte) error {
	return zw.Add(name, strings.NewReader(string(data)), true, build.Epoch)
}

// Close removes the session's temporary content.
func (s *Session) Close() error {
	s.unregister()
	if s.keep {
		return nil
	}
	return os.RemoveAll(s.Dir)
}

// KeepContent leaves the session's content in place past Close, for
// extracting from its D: save later (Retry).
func (s *Session) KeepContent() { s.keep = true }

// SaveFiles are the save files a session can produce.
type SaveFiles struct {
	PureZip string // <name>.pure.zip: C: changes, shell and plain models
	DDrive  string // <name>-<HASH>.sav: D: changes, OS image model
	CDrive  string // <name>-CDRIVE.sav: C: changes, OS image model
}

// SaveFiles returns the save file paths for this session in saveDir. The
// D: save's name needs the session content's disk hash, which disk gives.
func (s *Session) SaveFiles(saveDir string, disk *vdisk.Disk) SaveFiles {
	sf := SaveFiles{
		PureZip: filepath.Join(saveDir, s.Name+".pure.zip"),
		CDrive:  filepath.Join(saveDir, s.Name+"-CDRIVE.sav"),
	}
	if disk != nil {
		sf.DDrive = filepath.Join(saveDir, disk.SaveName(s.Name))
	}
	return sf
}

// osImagePath finds the OS image boot.os names in systemDir: DOSBox Pure
// matches it with the extension omitted (ReadAutoBoot).
func osImagePath(systemDir, osPath string) (string, error) {
	for _, ext := range []string{".vhd", ".img", ".VHD", ".IMG"} {
		p := filepath.Join(systemDir, filepath.FromSlash(osPath)+ext)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("OS image %s not found in %s", osPath, systemDir)
}
