package runtime

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/DemiCloud/doszer/internal/manifest"
)

// Install recipes (specification §13.5): the model only. Nothing here runs
// an installer or touches the disk.

// Recipe is the install part of a runtime manifest: either an Image, or
// Media with an install.
type Recipe struct {
	Image string  `json:"image,omitempty" toml:"-"` // SHA-1 of a prebuilt image
	Media []Media `json:"media,omitempty" toml:"-"`
	Asks  []Ask   `json:"ask,omitempty" toml:"-"`
	Steps []Step  `json:"step,omitempty" toml:"-"`
}

// Media is one [[source.media]] entry: file-level hashes, since rips of a
// disc differ as images.
type Media struct {
	ID    string      `toml:"id"`
	Label string      `toml:"label"`
	Files []MediaFile `toml:"files"`
}

// MediaFile is a file of a medium and the SHA-1 of its content.
type MediaFile struct {
	Path string `toml:"path"`
	SHA1 string `toml:"sha1"`
}

// Ask is a value the user supplies when the recipe runs.
type Ask struct {
	Name   string `toml:"name"`
	Label  string `toml:"label"`
	Secret bool   `toml:"secret"`
}

// Step is one [[install.step]]; which keys apply depends on Do.
type Step struct {
	Do      string            `toml:"do"`
	Media   string            `toml:"media"`
	Floppy  string            `toml:"floppy"`
	From    string            `toml:"from"`
	To      string            `toml:"to"`
	File    string            `toml:"file"`
	Format  string            `toml:"format"`
	Set     map[string]string `toml:"set"`
	Command string            `toml:"command"`
	Args    []string          `toml:"args"`
}

// Step kinds (§13.5).
const (
	StepBoot     = "boot"
	StepCopy     = "copy"
	StepAnswers  = "answers"
	StepSetup    = "setup"
	StepShutdown = "shutdown"
)

var (
	sha1RE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	refRE  = regexp.MustCompile(`\$\{([^}]*)\}`)
)

type recipeDoc struct {
	Image *struct {
		SHA1 string `toml:"sha1"`
	} `toml:"image"`
	Source struct {
		Media []Media `toml:"media"`
	} `toml:"source"`
	Install *struct {
		Ask  []Ask  `toml:"ask"`
		Step []Step `toml:"step"`
	} `toml:"install"`
}

// ParseRecipe reads the recipe of a runtime manifest, reporting every error
// together. nil, nil when the manifest has neither [image] nor [install].
func ParseRecipe(data []byte) (*Recipe, error) {
	var d recipeDoc
	if err := toml.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("install recipe: %w", err)
	}
	if d.Image == nil && d.Install == nil {
		return nil, nil
	}
	r := &Recipe{Media: d.Source.Media}
	var errs []error
	if d.Image != nil {
		if d.Install != nil || len(d.Source.Media) > 0 {
			errs = append(errs, errors.New("[image] and an install recipe are exclusive"))
		}
		if !sha1RE.MatchString(d.Image.SHA1) {
			errs = append(errs, errors.New("image: sha1 is not 40 lower case hexadecimal digits"))
		}
		r.Image = d.Image.SHA1
	}
	if d.Install != nil {
		r.Asks, r.Steps = d.Install.Ask, d.Install.Step
		errs = append(errs, r.validateInstall()...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("install recipe: %w", err)
	}
	return r, nil
}

func (r *Recipe) validateInstall() []error {
	var errs []error
	media := map[string]bool{}
	for _, m := range r.Media {
		switch {
		case !tagRE.MatchString(m.ID):
			errs = append(errs, fmt.Errorf("source.media: id %q is not a tag", m.ID))
		case media[m.ID]:
			errs = append(errs, fmt.Errorf("source.media: id %q twice", m.ID))
		}
		media[m.ID] = true
		if len(m.Files) == 0 {
			errs = append(errs, fmt.Errorf("source.media %s: needs at least one file", m.ID))
		}
		for _, f := range m.Files {
			if err := manifest.CheckPath(f.Path); err != nil {
				errs = append(errs, fmt.Errorf("source.media %s: file path: %w", m.ID, err))
			}
			if !sha1RE.MatchString(f.SHA1) {
				errs = append(errs, fmt.Errorf("source.media %s: %s: sha1 is not 40 lower case hexadecimal digits", m.ID, f.Path))
			}
		}
	}
	asks := map[string]bool{}
	for _, a := range r.Asks {
		switch {
		case !tagRE.MatchString(a.Name):
			errs = append(errs, fmt.Errorf("install.ask: name %q is not a tag", a.Name))
		case asks[a.Name]:
			errs = append(errs, fmt.Errorf("install.ask: %q twice", a.Name))
		}
		asks[a.Name] = true
	}
	if len(r.Steps) == 0 {
		errs = append(errs, errors.New("install: needs at least one step"))
	}
	path := func(i int, key, v string) {
		if err := manifest.CheckPath(v); err != nil {
			errs = append(errs, fmt.Errorf("install step %d: %s: %w", i+1, key, err))
		}
	}
	for i, s := range r.Steps {
		if (s.Do == StepBoot || s.Do == StepCopy) && !media[s.Media] {
			errs = append(errs, fmt.Errorf("install step %d: media %q is not a source.media id", i+1, s.Media))
		}
		switch s.Do {
		case StepBoot:
			if s.Floppy != "" {
				path(i, "floppy", s.Floppy)
			}
		case StepCopy:
			path(i, "from", s.From)
			path(i, "to", s.To)
		case StepAnswers:
			path(i, "file", s.File)
			if s.Format != "msbatch" {
				errs = append(errs, fmt.Errorf("install step %d: format %q is not defined (msbatch)", i+1, s.Format))
			}
			for k, v := range s.Set {
				for _, m := range refRE.FindAllStringSubmatch(v, -1) {
					if !asks[m[1]] {
						errs = append(errs, fmt.Errorf("install step %d: set %s: ${%s} is not an install.ask", i+1, k, m[1]))
					}
				}
			}
		case StepSetup:
			path(i, "command", s.Command)
		case StepShutdown:
		default:
			errs = append(errs, fmt.Errorf("install step %d: do %q is not a step kind", i+1, s.Do))
		}
	}
	return errs
}

// Params are the values of a Windows 98 SE batch setup. Its String and
// GoString redact the product key, so that formatting a Params for a log
// never writes it.
type Params struct {
	ProductKey   string // asked, secret
	UserName     string
	Organization string
	ComputerName string
	Workgroup    string
	TimeZone     string // a Windows time zone name, e.g. "Pacific"
	CDDrive      string // drive letter the boot floppy's CD gets, default "D"
}

func (p Params) String() string   { p.ProductKey = redacted(p.ProductKey); return p.fmtFields() }
func (p Params) GoString() string { return p.String() }

func redacted(k string) string {
	if k == "" {
		return ""
	}
	return "<redacted>"
}

func (p Params) fmtFields() string {
	return fmt.Sprintf("{key:%s user:%q org:%q computer:%q workgroup:%q tz:%q}",
		p.ProductKey, p.UserName, p.Organization, p.ComputerName, p.Workgroup, p.TimeZone)
}

var (
	keyRE  = regexp.MustCompile(`^[A-Z0-9]{5}(-[A-Z0-9]{5}){4}$`)
	nameRE = regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,32}$`)
	compRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,15}$`)
	driveR = regexp.MustCompile(`^[D-Z]$`)
)

// Validate rejects values that would break the INF syntax or the
// documented limits (a NetBIOS computer name is at most 15 characters).
// Errors never contain the product key.
func (p Params) Validate() error {
	var errs []error
	if !keyRE.MatchString(p.ProductKey) {
		errs = append(errs, errors.New("product key is not five groups of five letters or digits"))
	}
	if !nameRE.MatchString(p.UserName) {
		errs = append(errs, errors.New("user name: 1 to 32 letters, digits, space . _ -"))
	}
	if p.Organization != "" && !nameRE.MatchString(p.Organization) {
		errs = append(errs, errors.New("organization: 1 to 32 letters, digits, space . _ -"))
	}
	if !compRE.MatchString(p.ComputerName) {
		errs = append(errs, errors.New("computer name: 1 to 15 letters, digits, -"))
	}
	if p.Workgroup != "" && !compRE.MatchString(p.Workgroup) {
		errs = append(errs, errors.New("workgroup: 1 to 15 letters, digits, -"))
	}
	if p.TimeZone != "" && !nameRE.MatchString(p.TimeZone) {
		errs = append(errs, errors.New("time zone: letters, digits, space . _ -"))
	}
	if p.CDDrive != "" && !driveR.MatchString(p.CDDrive) {
		errs = append(errs, errors.New("CD drive: a letter D to Z"))
	}
	return errors.Join(errs...)
}

func crlf(lines []string) []byte {
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

// MSBatch is MSBATCH.INF for an unattended Windows 98 SE install, CRLF.
//
// Relied on, from Microsoft's documented batch setup (Windows 98 Resource
// Kit, "Batch 98" and the MSBATCH.INF reference): the file is an INF read
// by SETUP; [BatchSetup] Version=3.0 and SaveRegistry=1; [Setup] with
// Express=1 (no prompts), InstallDir, InstallType (3 = typical),
// ProductKey, NoPrompt2Boot=1; [NameAndOrg] Name, Org, Display=0;
// [Network] ComputerName, Workgroup, Description; [Setup] TimeZone.
//
// UNVERIFIED until probed with real media: every key name above beyond
// those marked in the Resource Kit from memory, InstallType=3 meaning, the
// TimeZone value format, and the RunOnce shutdown below. The shutdown is
// an AddReg into HKLM RunOnce that calls SHExitWindowsEx(1) (shut down);
// whether [Setup] runs the [Final] install section is a guess.
//
// The product key is written to the returned bytes only; Validate errors
// and String never contain it.
func MSBatch(p Params) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("MSBATCH.INF: %w", err)
	}
	wg := p.Workgroup
	if wg == "" {
		wg = "WORKGROUP"
	}
	tz := p.TimeZone
	if tz == "" {
		tz = "Greenwich"
	}
	return crlf([]string{
		"[BatchSetup]",
		"Version=3.0 (32-bit)",
		"SaveRegistry=1",
		"",
		"[Setup]",
		"Express=1",
		`InstallDir="C:\WINDOWS"`,
		"InstallType=3",
		`ProductKey="` + p.ProductKey + `"`,
		"NoPrompt2Boot=1",
		`TimeZone="` + tz + `"`,
		"Install=Final",
		"",
		"[NameAndOrg]",
		`Name="` + p.UserName + `"`,
		`Org="` + p.Organization + `"`,
		"Display=0",
		"",
		"[Network]",
		`ComputerName="` + p.ComputerName + `"`,
		`Workgroup="` + wg + `"`,
		`Description="` + p.ComputerName + `"`,
		"",
		"[Final]",
		"AddReg=Final.AddReg",
		"",
		"[Final.AddReg]",
		`HKLM,"Software\Microsoft\Windows\CurrentVersion\RunOnce","zzEnd",,"rundll32.exe shell32.dll,SHExitWindowsEx 1"`,
	}), nil
}

// BootScripts are CONFIG.SYS and AUTOEXEC.BAT for the boot floppy, CRLF:
// load a CD driver, copy \WIN98 of the CD to C:\WIN98, then run SETUP with
// the batch file at C:\MSBATCH.INF (an earlier step writes it) and switches
// that skip the prompts.
//
// Read from the 98 SE CD's own boot floppy: it carries HIMEM.SYS,
// OAKCDROM.SYS and MSCDEX.EXE and uses /D:OEMCD001; it has no XCOPY, so the
// copy runs the CD's TOOLS\OLDMSDOS\XCOPY.EXE. SETUP's documented switches
// are /IW (skip the license check), /IE (skip the Startup disk), /IS (skip
// ScanDisk), /ID (skip the disk space check), batch file first.
//
// UNVERIFIED, and BLOCKED in DOSBox Pure: the CD's floppy image cannot be
// booted from a file. Its boot sector loads JO.SYS (2 KB, no IO.SYS or
// MSDOS.SYS on the floppy), a stub that expects the El Torito CD boot
// environment; booted as a plain image it shows a cursor, and renaming the
// boot sector entry to IO.SYS gives a black screen. Alternatives: boot a
// real Windows 98 boot floppy image (supplied, not from the CD), or run
// SETUP from DOSBox Pure's DOS with the CD as D: (untested).
// Also unverified: that cdDrive is the CD's letter and that C: is ready.
func BootScripts(cdDrive string) (config, autoexec []byte, err error) {
	if cdDrive == "" {
		cdDrive = "D"
	}
	if !driveR.MatchString(cdDrive) {
		return nil, nil, errors.New("boot scripts: CD drive: a letter D to Z")
	}
	config = crlf([]string{
		"DEVICE=A:\\HIMEM.SYS /TESTMEM:OFF",
		"DEVICE=A:\\OAKCDROM.SYS /D:OEMCD001",
		"DOS=HIGH,UMB",
		"LASTDRIVE=Z",
		"FILES=30",
		"BUFFERS=20",
	})
	autoexec = crlf([]string{
		"@ECHO OFF",
		"PATH=A:\\;C:\\",
		`MSCDEX.EXE /D:OEMCD001 /L:` + cdDrive,
		cdDrive + `:\TOOLS\OLDMSDOS\XCOPY.EXE ` + cdDrive + `:\WIN98 C:\WIN98\ /E /I /Y`,
		`C:`,
		`CD \WIN98`,
		`SETUP.EXE C:\MSBATCH.INF /IW /IE /IS /ID`,
	})
	return config, autoexec, nil
}
