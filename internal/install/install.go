package install

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/fat"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/platform"
	"github.com/DemiCloud/doszer/internal/start"
	"github.com/DemiCloud/doszer/internal/status"
	"github.com/DemiCloud/doszer/internal/vdisk"
	"github.com/DemiCloud/doszer/internal/vhd"
)

// Options configures an install.
type Options struct {
	Source string // source directory (with DOSZ.TOML) to extract into

	SystemDir, SaveDir string // DOSBox Pure's directories; see Discover

	Dir        string // folder to extract, relative to the drive root; chosen automatically if empty
	Drive      string // OS image model: "C" or "D" to extract from that drive's changes; "" for D:, else C: when D: didn't change
	Force      bool   // overwrite differing files in the source
	DryRun     bool   // report without writing
	Keep       bool   // keep a session's save files after extracting
	ExpectFrom string // an archive whose files an unattended result must reproduce, instead of install.expect
	ShotDir    string // an unattended session saves a screenshot here every 2 s of emulated time

	From      string            // extract from this save or disk image instead of running DOSBox Pure
	Content   string            // the content a D: .sav (or .pure.zip) was made over
	Template  string            // pristine disk image a --from .vhd/.img is compared against
	Templates map[string]string // configured templates by OS image path, the fallback for Template

	Parent     string   // built archive of boot.parent, instead of one found in ParentDirs
	ParentDirs []string // folders to find boot.parent's archive in

	OS        string            // OS image an OS image session boots instead of boot.os (e.g. a plain install image)
	InstallOS map[string]string // configured install images by boot.os, the fallback for OS

	session bool   // extracting what a session just wrote (Extract's modifiedOK)
	name    string // the game's name, for pickDir

	install *manifest.Install // [install]: the session is unattended and its result is hashed (§5.14)
	trim    []string          // layout.trim, for an unattended result
}

// sessionOS is the OS image an OS image session boots, and a -CDRIVE.sav
// is read over: opts.OS, else the configured install image for boot.os,
// else boot.os itself.
func sessionOS(opts Options, m *manifest.Manifest) string {
	if opts.OS != "" {
		return opts.OS
	}
	if img := opts.InstallOS[m.Boot.OS]; img != "" {
		return img
	}
	return m.Boot.OS
}

// checkDiffSafe rejects a dynamic VHD as an OS image session's C:. With
// "Save Difference Per Content", DOSBox Pure decides whether a written
// sector changed by comparing it against the image file's bytes at
// sector*512 (src/ints/bios_disk.cpp, imageDisk::Write_AbsoluteSector),
// which for a dynamic VHD aren't that sector: a write that matches those
// bytes - typically an all-zero sector - is dropped, and the sector reads
// back as the image's old content. A raw image or fixed VHD stores sector
// N at sector*512, so the comparison holds.
func checkDiffSafe(systemDir, osPath string) error {
	img, err := osImagePath(systemDir, osPath)
	if err != nil {
		return err
	}
	d, err := vhd.Open(img)
	if errors.Is(err, vhd.ErrNotVHD) {
		return nil // a raw image
	}
	if err != nil {
		return err
	}
	defer d.Close()
	if d.Type() == vhd.TypeDynamic {
		return fmt.Errorf("%s is a dynamic VHD: DOSBox Pure's Save Difference mode loses writes on one (https://github.com/DemiCloud/doszer/wiki/Install); convert it to a fixed VHD or raw .img, e.g. qemu-img convert -O vpc -o subformat=fixed", img)
	}
	return nil
}

// osDriveDir picks the folder to extract from an OS image's C: changes:
// Windows changes its own files during any session, so WINDOWS/ and files
// in the root don't count.
func osDriveDir(changes []Change, name string) (dir, why string, err error) {
	var own []Change
	for _, c := range changes {
		top, _, nested := strings.Cut(c.Path, "/")
		if nested && !strings.EqualFold(top, "WINDOWS") {
			own = append(own, c)
		}
	}
	return pickDir(own, name)
}

// Report is what an install found and did.
type Report struct {
	Drive     string   // the drive extracted from, as the guest saw it ("C:" or "D:")
	Detected  bool     // Drive was chosen by what changed: C:, as D: didn't
	Dir       string   // folder extracted
	More      []string // install.dir's folders after Dir
	DirWhy    string   // why Dir was chosen, when install chose it
	Changes   []Change // changes on that drive
	Extracted *Extracted

	// Hash is an unattended installation's result hash (§5.14), to record
	// as install.expect.
	Hash    string
	Verdict string   // set when the result matched the expected hash: what matched
	Other   []Change // changes on another drive (C: in the OS image model), reported only
	Skipped []string // source files left out of the session
	Kept    []string // save files left in place

	// Plain model only: the programs the install added that could start
	// the game (StartPrograms, as DOS paths), and the one set as
	// boot.exec when the manifest had none (start.Exec), else "".
	Programs []string
	Exec     string

	// OS image model: RegistryFile as a DOS path, holding the registry
	// entries the installer added for its program (exportRegistry), and
	// how many values; "" if it added none.
	Registry       string
	RegistryValues int

	// OS image model: DLLs the installer put in Windows' folders that the
	// extracted programs import, copied beside them (copyImportedDLLs).
	DLLs []DLLCopy

	// Retry, when a session's changes span folders none of which stands
	// out (DirChoiceError): what extracting one of them takes without
	// running the session again.
	Retry *Retry
}

// ResultEnv names a file install writes its Retry to as JSON, if it has
// one: how the window, running install as a child process, learns which
// folders to offer when the changes span several.
const ResultEnv = "DOSZER_INSTALL_RESULT"

// ReadRetry reads the Retry an install wrote to the ResultEnv file p; nil
// if it wrote none.
func ReadRetry(p string) *Retry {
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		return nil
	}
	var r Retry
	if json.Unmarshal(data, &r) != nil || len(r.Folders) == 0 || r.From == "" {
		return nil
	}
	return &r
}

// Retry is how to extract a session's changes once the folder is chosen:
// install --from From (--content Content) --dir <one of Folders>. The
// save, and the content if a D: save needs it, are kept for it.
type Retry struct {
	Drive   string   `json:"drive"` // "C:" or "D:"
	Folders []Folder `json:"folders"`
	From    string   `json:"from"`
	Content string   `json:"content,omitempty"`
}

// Run runs an install session, or reads opts.From, and extracts the
// result into the source.
func Run(opts Options) (*Report, error) {
	m, err := manifest.Load(opts.Source)
	if err != nil {
		return nil, err
	}
	opts.name = m.Name
	if m.Install != nil && opts.From == "" {
		opts.install, opts.trim = m.Install, m.Layout.Trim
	}
	switch d := strings.ToUpper(strings.TrimSuffix(opts.Drive, ":")); d {
	case "":
	case "C", "D":
		if m.Model() != manifest.ModelOS {
			return nil, errors.New("--drive applies only to an OS image session (boot.os)")
		}
		opts.Drive = d
	default:
		return nil, fmt.Errorf("--drive %s: must be c or d", opts.Drive)
	}
	if m.Model() == manifest.ModelOS {
		session := *m
		session.Boot.OS = sessionOS(opts, m)
		m = &session
	}
	var rep *Report
	if opts.From != "" {
		rep, err = runFrom(opts, m)
	} else {
		rep, err = runSession(opts, m)
	}
	if err == nil {
		err = setStartProgram(rep, m, opts)
	}
	return rep, err
}

// setStartProgram fills rep.Programs for a plain model install to C:, and
// sets boot.exec to the program the game most likely starts with
// (start.Exec, the same pick as init's and the start list's) if the
// manifest has none. Not in a dry run: the pick reads the extracted
// programs.
func setStartProgram(rep *Report, m *manifest.Manifest, opts Options) error {
	if m.Model() != manifest.ModelPlain || rep.Drive != "C:" || rep.Extracted == nil {
		return nil
	}
	for _, p := range StartPrograms(rep.Changes, rep.Dir) {
		rep.Programs = append(rep.Programs, DOSPath(rep.Drive, p))
	}
	if m.Boot.Exec != "" || opts.DryRun {
		return nil
	}
	progs, err := platform.Scan(opts.Source)
	if err != nil {
		return nil // no pick; the programs are listed
	}
	if p, ok := platform.DOSPath(start.Exec(opts.Source, progs, m.Name)); ok && p != "" {
		rep.Exec = p
		return manifest.SetExecFile(opts.Source, rep.Exec)
	}
	return nil
}

// runSession runs an install session under DOSBox Pure and extracts what
// it wrote.
func runSession(opts Options, m *manifest.Manifest) (*Report, error) {
	opts.session = true
	env, err := Discover(opts.SystemDir, opts.SaveDir)
	env.ShotDir = opts.ShotDir
	if err != nil {
		return nil, err
	}
	if m.Model() != manifest.ModelPlain && env.SystemDir == "" {
		return nil, errors.New("no system directory to find the OS image or shell in (set paths.system or pass --system-dir)")
	}
	if m.Model() == manifest.ModelOS {
		if err := checkDiffSafe(env.SystemDir, m.Boot.OS); err != nil {
			return nil, err
		}
	}
	parent, err := FindParent(m, opts.Parent, opts.ParentDirs)
	if err != nil {
		return nil, err
	}
	s, err := Prepare(opts.Source, m, parent)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if m.Install != nil {
		status.Step("Running the installer unattended (up to %v)", m.Install.Limit())
	} else {
		status.Step("DOSBox Pure is running: install the game, then close its window")
	}
	if err := launch(env, s); err != nil {
		return nil, err
	}

	status.Step("Reading the session's changes")
	rep := &Report{Skipped: s.Skipped}
	var saves []string
	switch s.Model {
	case manifest.ModelOS:
		saves, err = collectOS(rep, s, env, opts)
	default:
		saves, err = collectPure(rep, s, env, opts)
	}
	if err != nil {
		rep.Kept = saves
		var dc *DirChoiceError
		if errors.As(err, &dc) {
			rep.Retry = retry(rep, s, saves, dc)
		}
		return rep, err
	}
	if opts.Keep || opts.DryRun {
		rep.Kept = saves
	} else {
		for _, p := range saves {
			os.Remove(p)
		}
	}
	return rep, nil
}

// retry is how to extract one of dc's folders from the session's kept
// save: the drive's save, and for D: the session content it was made
// over, kept past the session.
func retry(rep *Report, s *Session, saves []string, dc *DirChoiceError) *Retry {
	r := &Retry{Drive: rep.Drive, Folders: dc.Folders}
	for _, p := range saves {
		cdrive := cdriveSave.MatchString(p) || strings.HasSuffix(strings.ToLower(p), ".pure.zip")
		if cdrive == (rep.Drive != "D:") {
			r.From = p
		}
	}
	if rep.Drive == "D:" {
		s.KeepContent()
		r.Content = s.Content
	}
	return r
}

// collectOS reads an OS image session: D: from the content's synthesized
// disk and its <name>-<HASH>.sav, C: from the OS image and its
// <name>-CDRIVE.sav (reported, not extracted: C: is shared by every
// archive using the image).
func collectOS(rep *Report, s *Session, env Env, opts Options) ([]string, error) {
	if s.HasParent {
		return collectChild(rep, s, env, opts)
	}
	base, zr, err := vdisk.Open(s.Content, vdisk.DefaultFreeSpaceMB)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	sf := s.SaveFiles(env.SaveDir, base)
	var saves []string

	if _, err := os.Stat(sf.CDrive); err == nil {
		saves = append(saves, sf.CDrive)
		img, err := osImagePath(env.SystemDir, s.OS)
		if err != nil {
			return saves, err
		}
		// A setup that only installs to C: (common under Windows 9x)
		// leaves D: unchanged - Windows may still write a D: save with
		// nothing in it - and adds a folder to C:: then C: is where the
		// game is.
		_, dErr := os.Stat(sf.DDrive)
		if opts.Drive == "" && !dChanged(s, sf, opts) && cInstalled(img, sf.CDrive) {
			rep.Detected = true
			opts.Drive = "C"
		}
		if opts.Drive == "C" {
			rep.Drive = "C:"
			if dErr == nil {
				saves = append(saves, sf.DDrive)
			}
			return saves, extractOverlay(rep, img, sf.CDrive, opts)
		}
		status.Step("Comparing C: with the OS image")
		before, after, closeC, err := openOverlay(img, sf.CDrive)
		if err != nil {
			return saves, fmt.Errorf("C: changes: %w", err)
		}
		defer closeC()
		if rep.Other, err = Diff(before, after); err != nil {
			return saves, fmt.Errorf("C: changes: %w", err)
		}
		if err := extractD(rep, s, sf, &saves, opts); err != nil {
			return saves, err
		}
		// D:'s programs are in the source now (not in a dry run, which
		// then finds none to scan).
		if err := copyImportedDLLs(rep, os.DirFS(opts.Source), after, rep.Other, opts); err != nil {
			return saves, err
		}
		return saves, exportRegistry(rep, before, after, opts)
	} else if opts.Drive == "C" {
		return saves, errors.New("the session left no C: changes")
	}
	return saves, extractD(rep, s, sf, &saves, opts)
}

// collectChild reads a session whose content has a parent archive. The
// content's D: is DOSBox Pure's union of the whole chain, which vdisk does
// not rebuild, so its <name>-<HASH>.sav is found by name and not read: a
// child's result is what the installer added to C:. A D: save only means
// Windows touched the drive (it writes one even when nothing changed).
func collectChild(rep *Report, s *Session, env Env, opts Options) ([]string, error) {
	cdrive := filepath.Join(env.SaveDir, s.Name+"-CDRIVE.sav")
	var saves []string
	if _, err := os.Stat(cdrive); err != nil {
		return nil, errors.New("the session left no C: changes: an installer of an expansion must install to C:")
	}
	saves = append(saves, cdrive)
	if dsav, _ := filepath.Glob(filepath.Join(env.SaveDir, s.Name+"-????????.sav")); len(dsav) > 0 {
		saves = append(saves, dsav...)
	}
	img, err := osImagePath(env.SystemDir, s.OS)
	if err != nil {
		return saves, err
	}
	opts.Drive = "C"
	rep.Drive = "C:"
	return saves, extractOverlay(rep, img, cdrive, opts)
}

// dChanged reports whether an OS image session changed D:: a D: save
// with any file change in it (a dry run of extractD).
func dChanged(s *Session, sf SaveFiles, opts Options) bool {
	if _, err := os.Stat(sf.DDrive); err != nil {
		return false
	}
	var r Report
	opts.DryRun = true
	var saves []string
	if err := extractD(&r, s, sf, &saves, opts); err != nil {
		return true // can't tell: D: it is, and its error shows
	}
	return len(r.Changes) > 0
}

// cInstalled reports whether a session's C: changes include a folder
// outside WINDOWS: what an installer adds (C:\SIERRA\ANTARA), not
// Windows' own bookkeeping.
func cInstalled(img, cdrive string) bool {
	before, after, closeC, err := openOverlay(img, cdrive)
	if err != nil {
		return false
	}
	defer closeC()
	changes, err := Diff(before, after)
	if err != nil {
		return false
	}
	for _, c := range changes {
		top, _, nested := strings.Cut(c.Path, "/")
		if nested && !strings.EqualFold(top, "WINDOWS") {
			return true
		}
	}
	return false
}

// extractD extracts an OS image session's D: changes.
func extractD(rep *Report, s *Session, sf SaveFiles, saves *[]string, opts Options) error {
	if _, err := os.Stat(sf.DDrive); err != nil {
		return errors.New("the session left no D: changes: install the game to D:")
	}
	*saves = append(*saves, sf.DDrive)
	rep.Drive = "D:"
	status.Step("Reading D: changes")
	return extractVDisk(rep, s.Content, sf.DDrive, opts)
}

// extractVDisk extracts from a content's D: disk with a .sav applied.
func extractVDisk(rep *Report, content, sav string, opts Options) error {
	before, zr1, err := vdisk.Open(content, vdisk.DefaultFreeSpaceMB)
	if err != nil {
		return err
	}
	defer zr1.Close()
	after, zr2, err := vdisk.Open(content, vdisk.DefaultFreeSpaceMB)
	if err != nil {
		return err
	}
	defer zr2.Close()
	f, err := after.OpenSave(sav)
	if err != nil {
		return err
	}
	defer f.Close()

	bfs, err := fat.Open(before)
	if err != nil {
		return err
	}
	afs, err := fat.Open(after)
	if err != nil {
		return fmt.Errorf("D: with changes applied: %w", err)
	}
	if rep.Changes, err = Diff(bfs, afs); err != nil {
		return err
	}
	return extract(rep, afs, opts)
}

// collectPure reads a shell or plain session's <name>.pure.zip.
func collectPure(rep *Report, s *Session, env Env, opts Options) ([]string, error) {
	sf := s.SaveFiles(env.SaveDir, nil)
	if _, err := os.Stat(sf.PureZip); err != nil {
		return nil, errors.New("the session left no C: changes")
	}
	rep.Drive = "C:"
	return []string{sf.PureZip}, extractPureZip(rep, sf.PureZip, s.Content, opts)
}

func extractPureZip(rep *Report, p, content string, opts Options) error {
	pz, err := OpenPureZip(p)
	if err != nil {
		return err
	}
	defer pz.Close()
	var cfs fs.FS
	if content != "" {
		zr, err := zip.OpenReader(content)
		if err != nil {
			return err
		}
		defer zr.Close()
		cfs = zr
	}
	rep.Changes = pz.Changes(cfs)
	return extract(rep, pz, opts)
}

func extract(rep *Report, src fs.FS, opts Options) error {
	if !anyWritten(rep.Changes) {
		// Nothing to extract - not an error: a game that comes installed
		// may only have had its setup run, and DOSBox Pure doesn't save a
		// file rewritten with the same content (src/dos/drive_union.cpp,
		// "If content matches, don't store in save file").
		return nil
	}
	rep.Dir = strings.Trim(filepath.ToSlash(opts.Dir), "/.")
	var more []string // install.dir's folders after the first
	if opts.Dir == "" && opts.install != nil && len(opts.install.Dir) > 0 {
		for i, d := range opts.install.Dir {
			d = strings.Trim(filepath.ToSlash(d), "/.")
			if i == 0 {
				rep.Dir = d
			} else {
				more = append(more, d)
			}
		}
		rep.More = more
		rep.DirWhy = "install.dir"
	} else if opts.Dir == "" { // "/" asks for the root
		var err error
		if rep.Dir, rep.DirWhy, err = pickDir(rep.Changes, opts.name); err != nil {
			return err
		}
	}
	var err error
	changes := rep.Changes
	if opts.install != nil {
		// Unattended (§5.14): the result is the captured files, checked
		// against install.expect before anything is written.
		captured := Captured(rep.Changes, rep.Dir, opts.trim, more...)
		changes = captured // trimmed files are not extracted, so a rerun can't conflict on them
		sums, err := Sums(src, captured)
		if err != nil {
			return err
		}
		rep.Hash = HashSums(sums)
		want, wantSums := opts.install.Expect, []FileSum(nil)
		if opts.ExpectFrom != "" {
			if wantSums, err = ArchiveSums(opts.ExpectFrom, rep.Dir, opts.trim, more...); err != nil {
				return fmt.Errorf("--expect-from: %w", err)
			}
			wantSums = WithoutDerived(wantSums, rep.Changes)
			want = HashSums(wantSums)
		}
		switch {
		case want == "":
		case want == rep.Hash:
			rep.Verdict = fmt.Sprintf("the result matches the expected hash %s (%d files): the installation reproduced it exactly", want, len(captured))
		default:
			what := "install.expect"
			if opts.ExpectFrom != "" {
				what = filepath.Base(opts.ExpectFrom)
			}
			msg := fmt.Sprintf("the installation's result doesn't match "+what+": got %s, want %s (%d files; nothing was written)", rep.Hash, want, len(captured))
			for _, d := range DiffSums(wantSums, sums) {
				msg += "\n  " + d
			}
			return errors.New(msg)
		}
	}
	rep.Extracted, err = Extract(src, changes, rep.Dir, opts.Source, opts.Force, opts.session, opts.DryRun, more...)
	return err
}

// anyWritten reports whether changes added or modified any file.
func anyWritten(changes []Change) bool {
	for _, c := range changes {
		if c.Kind != Deleted {
			return true
		}
	}
	return false
}

// openOverlay opens a disk image's file system as it is (before) and
// with a .sav applied (after), until closeAll is called.
func openOverlay(image, sav string) (before, after fs.FS, closeAll func(), err error) {
	disk, size, closeDisk, err := openDisk(image)
	if err != nil {
		return nil, nil, nil, err
	}
	f, err := os.Open(sav)
	if err != nil {
		closeDisk()
		return nil, nil, nil, err
	}
	closeAll = func() { f.Close(); closeDisk() }
	info, err := f.Stat()
	if err == nil {
		var ov io.ReaderAt
		if ov, err = vdisk.NewOverlay(disk, size, f, info.Size()); err == nil {
			if before, err = fat.Open(disk); err == nil {
				after, err = fat.Open(ov)
			}
		}
	}
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}
	return before, after, closeAll, nil
}

// openDisk opens a VHD, or failing that a raw disk image.
func openDisk(p string) (io.ReaderAt, int64, func() error, error) {
	d, err := vhd.Open(p)
	if err == nil {
		return d, d.Size(), d.Close, nil
	}
	if !errors.Is(err, vhd.ErrNotVHD) {
		return nil, 0, nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, nil, err
	}
	return f, info.Size(), f.Close, nil
}

var cdriveSave = regexp.MustCompile(`(?i)-CDRIVE\.sav$`)
var ddriveSave = regexp.MustCompile(`(?i)-([0-9A-F]{8})\.sav$`)

// runFrom extracts from an existing save or disk image.
func runFrom(opts Options, m *manifest.Manifest) (*Report, error) {
	rep := &Report{}
	from := opts.From
	lower := strings.ToLower(from)
	switch {
	case strings.HasSuffix(lower, ".pure.zip"):
		rep.Drive = "C:"
		return rep, extractPureZip(rep, from, opts.Content, opts)

	case cdriveSave.MatchString(from):
		if m.Boot.OS == "" {
			return nil, errors.New("a -CDRIVE.sav needs the manifest's boot.os (or --os), the OS image it was made over")
		}
		systemDir := opts.SystemDir
		if systemDir == "" {
			systemDir = config.FindSystemDir().Path
		}
		img, err := osImagePath(systemDir, m.Boot.OS)
		if err != nil {
			return nil, err
		}
		rep.Drive = "C:"
		return rep, extractOverlay(rep, img, from, opts)

	case strings.HasSuffix(lower, ".sav"):
		if opts.Content == "" {
			return nil, errors.New("a D: .sav needs --content, the archive it was made over")
		}
		d, zr, err := vdisk.Open(opts.Content, vdisk.DefaultFreeSpaceMB)
		if err != nil {
			return nil, err
		}
		zr.Close()
		if g := ddriveSave.FindStringSubmatch(from); g != nil && !strings.EqualFold(g[1], fmt.Sprintf("%08X", d.Hash)) {
			return nil, fmt.Errorf("%s was made over different content: %s hashes to %08X, not %s", filepath.Base(from), filepath.Base(opts.Content), d.Hash, g[1])
		}
		rep.Drive = "D:"
		return rep, extractVDisk(rep, opts.Content, from, opts)

	case strings.HasSuffix(lower, ".vhd"), strings.HasSuffix(lower, ".img"):
		if opts.Template == "" {
			opts.Template = opts.Templates[m.Boot.OS]
		}
		return rep, extractImage(rep, from, opts)
	}
	return nil, fmt.Errorf("%s: --from takes a .sav, .pure.zip, .vhd or .img", from)
}

func extractOverlay(rep *Report, image, sav string, opts Options) error {
	status.Step("Reading C: changes")
	bfs, afs, closeAll, err := openOverlay(image, sav)
	if err != nil {
		return err
	}
	defer closeAll()
	if rep.Changes, err = Diff(bfs, afs); err != nil {
		return err
	}
	if opts.Dir == "" && (opts.install == nil || len(opts.install.Dir) == 0) {
		if opts.Dir, rep.DirWhy, err = osDriveDir(rep.Changes, opts.name); err != nil {
			return err
		}
	}
	if err := extract(rep, afs, opts); err != nil {
		return err
	}
	if err := copyImportedDLLs(rep, afs, afs, rep.Changes, opts); err != nil {
		return err
	}
	return exportRegistry(rep, bfs, afs, opts)
}

// extractImage extracts from a whole disk image: compared against
// opts.Template if given, else every file under --dir counts as added.
func extractImage(rep *Report, image string, opts Options) error {
	disk, _, closeDisk, err := openDisk(image)
	if err != nil {
		return err
	}
	defer closeDisk()
	afs, err := fat.Open(disk)
	if err != nil {
		return err
	}
	rep.Drive = "C:"
	if opts.Template != "" {
		tdisk, _, closeT, err := openDisk(opts.Template)
		if err != nil {
			return err
		}
		defer closeT()
		bfs, err := fat.Open(tdisk)
		if err != nil {
			return err
		}
		if rep.Changes, err = Diff(bfs, afs); err != nil {
			return err
		}
		if err := extract(rep, afs, opts); err != nil {
			return err
		}
		if err := copyImportedDLLs(rep, afs, afs, rep.Changes, opts); err != nil {
			return err
		}
		return exportRegistry(rep, bfs, afs, opts)
	}
	if opts.Dir == "" {
		return errors.New("without a template to compare against, choose the folder to extract with --dir")
	}
	all, err := listFiles(afs)
	if err != nil {
		return err
	}
	for _, f := range all {
		rep.Changes = append(rep.Changes, Change{Path: f.path, Kind: Added, Size: f.size, Modified: f.mod})
	}
	sortChanges(rep.Changes)
	return extract(rep, afs, opts)
}
