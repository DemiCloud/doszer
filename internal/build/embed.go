package build

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/DemiCloud/doszer/internal/manifest"
	dosruntime "github.com/DemiCloud/doszer/internal/runtime"
)

// Embed asks for a system shell's files to be included in the archive
// instead of the archive naming the shell (spec §13.2).
type Embed struct {
	Shell        string // path of the shell archive to include; if empty, the manifest's shell in SystemDir
	SystemDir    string // the system directory the manifest's shell is looked up in
	AllowPrivate bool   // include a runtime not marked redistributable; noted in the archive comment
}

// Embedding limits: a shell is read like any hostile archive.
const (
	maxEmbedEntries = 100000
	maxEmbedBytes   = 2 << 30
	maxEmbedText    = 16 << 20 // larger files are not read for text normalization
)

// startFiles are what a shell starts, in the order DOSBox Pure looks
// (docs/dev/dosbox-pure.md, "Shell startup").
var startFiles = []string{"WINDOWS.BAT", "AUTOEXEC.BAT", "WINDOWS/WIN.COM"}

// shellPath is the archive e embeds: e.Shell, or the manifest's shell in
// e.SystemDir.
func shellPath(m *manifest.Manifest, e *Embed) (string, error) {
	if e.Shell != "" {
		return e.Shell, nil
	}
	rel := filepath.FromSlash(m.Boot.Shell) + ".dosz"
	if e.SystemDir == "" || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("embed: shell %q: no system directory to find it in", m.Boot.Shell)
	}
	return filepath.Join(e.SystemDir, rel), nil
}

// embedShell adds the files of the shell archive e.Shell to fs and makes
// m the plain model starting the shell's start file (§13.2). The returned
// function closes the shell archive and must run after the output is
// written.
func embedShell(fs *fileSet, m *manifest.Manifest, e *Embed) (*dosruntime.Runtime, func(), error) {
	if m.Boot.Shell == "" {
		return nil, nil, errors.New("embed: the manifest names no shell")
	}
	shell, err := shellPath(m, e)
	if err != nil {
		return nil, nil, err
	}
	e = &Embed{Shell: shell, AllowPrivate: e.AllowPrivate}
	zr, err := zip.OpenReader(e.Shell)
	if err != nil {
		return nil, nil, fmt.Errorf("embed %s: %w", e.Shell, err)
	}
	closeZip := func() { zr.Close() }
	rt, err := addShell(fs, zr, e)
	if err == nil {
		err = setStart(fs, m)
	}
	if err != nil {
		closeZip()
		return nil, nil, err
	}
	return rt, closeZip, nil
}

func addShell(fs *fileSet, zr *zip.ReadCloser, e *Embed) (*dosruntime.Runtime, error) {
	if len(zr.File) > maxEmbedEntries {
		return nil, fmt.Errorf("embed %s: %d entries", e.Shell, len(zr.File))
	}
	var rtData []byte
	var total uint64
	var errs []error
	type add struct {
		p    string
		e    *fileEntry
		size uint64
		crc  uint32
	}
	var adds []add
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") || strings.HasSuffix(f.Name, `\`) {
			continue
		}
		p := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		if err := manifest.CheckPath(p); err != nil {
			return nil, fmt.Errorf("embed %s: entry name %v", e.Shell, err)
		}
		total += f.UncompressedSize64
		if total > maxEmbedBytes {
			return nil, fmt.Errorf("embed %s: more than %d bytes", e.Shell, int64(maxEmbedBytes))
		}
		switch strings.ToUpper(p) {
		case "RUNTIME.TOML":
			if f.UncompressedSize64 > 64<<10 {
				return nil, fmt.Errorf("embed %s: RUNTIME.TOML is too large", e.Shell)
			}
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("embed %s: %w", e.Shell, err)
			}
			rtData, err = io.ReadAll(io.LimitReader(rc, 64<<10+1))
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("embed %s: %w", e.Shell, err)
			}
			continue
		case manifest.FileName, IconName:
			continue // the shell's own recipe and icon are not the archive's
		case "AUTOBOOT.DBP", "DOS.YML", "PADMAP.DBP":
			errs = append(errs, fmt.Errorf("the shell has %s, which the archive writes itself", p))
			continue
		}
		if !strings.Contains(p, "/") && strings.HasSuffix(strings.ToLower(p), ".parent") {
			errs = append(errs, fmt.Errorf("the shell has %s, a parent marker", p))
			continue
		}
		if _, ok := fs.get(p); ok {
			continue // the archive's own file wins (§13.2)
		}
		a := add{p, sourceEntry(zipSource(f), Epoch), f.UncompressedSize64, f.CRC32}
		// A text file a later rebuild normalizes (§6.6) is listed as that
		// leaves it, so the list stays true of the rebuilt archive.
		if f.UncompressedSize64 <= maxEmbedText {
			data, err := zipSource(f).Decompressed()
			if err != nil {
				return nil, fmt.Errorf("embed %s: %s: %w", e.Shell, p, err)
			}
			if IsTextFile(p, data) {
				data = NormalizeCRLF(data)
				a.size, a.crc = uint64(len(data)), crc32.ChecksumIEEE(data)
			}
		}
		adds = append(adds, a)
	}
	if rtData == nil {
		return nil, fmt.Errorf("embed %s: no RUNTIME.TOML: a runtime that is not declared redistributable cannot be embedded", e.Shell)
	}
	rt, err := dosruntime.Parse(rtData)
	if err != nil {
		return nil, fmt.Errorf("embed %s: %w", e.Shell, err)
	}
	if !rt.Redistributable && !e.AllowPrivate {
		errs = append(errs, fmt.Errorf("%s is not marked redistributable", rt.Name))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("embed %s: %w", e.Shell, err)
	}
	if len(rt.Files) > 0 {
		return nil, fmt.Errorf("embed %s: RUNTIME.TOML has files, which only an archive's does", e.Shell)
	}
	// The files added are listed, so that unembedding removes them and
	// nothing else (§13.2).
	sort.Slice(adds, func(i, j int) bool { return adds[i].p < adds[j].p })
	var list bytes.Buffer
	list.Write(rtData)
	if !bytes.HasSuffix(rtData, []byte("\n")) {
		list.WriteByte('\n')
	}
	for _, a := range adds {
		fs.set(a.p, a.e)
		fmt.Fprintf(&list, "\n[[files]]\npath = %s\nsize = %d\ncrc32 = '%08x'\n", strconv.Quote(a.p), a.size, a.crc)
	}
	fs.set("RUNTIME.TOML", dataEntry(list.Bytes(), Epoch))
	return rt, nil
}

// setStart replaces m's shell with the exec of the shell's start file.
func setStart(fs *fileSet, m *manifest.Manifest) error {
	for _, s := range startFiles {
		if p, ok := fs.canonical(s); ok {
			m.Boot.Shell = ""
			m.Boot.Exec = `C:\` + strings.ReplaceAll(p, "/", `\`)
			return nil
		}
	}
	return errors.New("embed: the archive has no WINDOWS.BAT, AUTOEXEC.BAT or WINDOWS\\WIN.COM to start")
}

func zipSource(f *zip.File) *RawSource {
	return &RawSource{
		Method:           f.Method,
		CRC32:            f.CRC32,
		CompressedSize:   f.CompressedSize64,
		UncompressedSize: f.UncompressedSize64,
		Decompressed: func() ([]byte, error) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		},
		Open: f.Open,
		Raw:  f.OpenRaw,
	}
}

// archiveRuntime is the runtime the archive in fs contains: its root
// RUNTIME.TOML, parsed; nil if there is none or it is not valid.
func archiveRuntime(fs *fileSet) *dosruntime.Runtime {
	e, ok := fs.get("RUNTIME.TOML")
	if !ok {
		return nil
	}
	data, err := e.peek()
	if err != nil || len(data) > 64<<10 {
		return nil
	}
	r, err := dosruntime.Parse(data)
	if err != nil {
		return nil
	}
	return r
}

// findRuntime is the runtime manifest of the shell or OS image m boots in
// systemDir; nil when there is none or it cannot be read.
func findRuntime(systemDir string, m *manifest.Manifest) *dosruntime.Runtime {
	if systemDir == "" {
		return nil
	}
	var cands []string
	shell := m.Boot.Shell != ""
	if shell {
		cands = []string{m.Boot.Shell + ".dosz"}
	} else if m.Boot.OS != "" {
		for _, ext := range []string{".vhd", ".img", ".VHD", ".IMG"} {
			cands = append(cands, m.Boot.OS+ext)
		}
	}
	for _, c := range cands {
		rel := filepath.FromSlash(c)
		if !filepath.IsLocal(rel) {
			return nil
		}
		p := filepath.Join(systemDir, rel)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		rt, _ := dosruntime.Read(p, shell)
		return rt
	}
	return nil
}

// applyRuntimeMachine sets the runtime's [machine] keys on m unless m sets
// them itself (§13.3).
func applyRuntimeMachine(m *manifest.Manifest, rt *dosruntime.Runtime) {
	if rt == nil || len(rt.Machine) == 0 {
		return
	}
	merged := manifest.Machine{}
	for k, v := range rt.Machine {
		merged[k] = v
	}
	for k, v := range m.Machine {
		merged[k] = v
	}
	m.Machine = merged
}

// addRuntimeMachine renders the runtime's [machine] defaults into DOS.YML
// (§13.3). The embedded manifest keeps only the game's own [machine], so a
// repack picks up a changed runtime.
func addRuntimeMachine(fs *fileSet, m *manifest.Manifest, rt *dosruntime.Runtime) error {
	if rt == nil || len(rt.Machine) == 0 {
		return nil
	}
	merged := *m
	applyRuntimeMachine(&merged, rt)
	var existing []byte
	if e, ok := fs.get("DOS.YML"); ok {
		b, err := e.peek()
		if err != nil {
			return fmt.Errorf("DOS.YML: %w", err)
		}
		existing = b
	}
	if data := BuildDOSYML(&merged, existing); data != nil {
		fs.set("DOS.YML", dataEntry(data, Epoch))
	}
	return nil
}
