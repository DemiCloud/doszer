package repack

import (
	"archive/zip"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/manifest"
	dosruntime "github.com/DemiCloud/doszer/internal/runtime"
	"github.com/DemiCloud/doszer/internal/status"
)

// startFiles are what an embedded shell starts (build's startFiles), as
// the exec build.setStart gives the archive.
var startFiles = []string{"WINDOWS.BAT", "AUTOEXEC.BAT", `WINDOWS\WIN.COM`}

// maxRuntimeScan caps how many shell archives are opened looking for the
// one an embedded runtime came from.
const maxRuntimeScan = 10000

// dropRuntime takes the runtime an archive contains (spec §13.2) out of
// entries and makes m name a shell again: shell if given, else the one in
// systemDir whose runtime manifest has the same name and version as the
// archive's RUNTIME.TOML. It removes the files RUNTIME.TOML lists that the
// archive still has as listed; a changed or unlisted file is the archive's
// own and stays. An archive with no RUNTIME.TOML only gets the
// shell named.
func dropRuntime(entries map[string]build.Entry, m *manifest.Manifest, shell, systemDir string) error {
	named := shell != ""
	var rtKey string
	for k := range entries {
		if strings.EqualFold(k, "RUNTIME.TOML") {
			rtKey = k
		}
	}
	if rtKey == "" {
		if shell == "" {
			return fmt.Errorf("the archive contains no runtime (no RUNTIME.TOML)")
		}
		m.Boot.Shell = shell
		return nil
	}
	data, err := entryData(entries[rtKey])
	if err != nil {
		return fmt.Errorf("RUNTIME.TOML: %w", err)
	}
	rt, err := dosruntime.Parse(data)
	if err != nil {
		return fmt.Errorf("RUNTIME.TOML: %w", err)
	}
	if systemDir == "" {
		return fmt.Errorf("the archive contains %s: finding its files needs a system directory (set paths.system or pass --system-dir)", rt.Label())
	}
	found, err := findShell(systemDir, rt)
	// Replacing the runtime (an upgrade) when its own version is gone from
	// the system directory: the files at the replacement's paths go, changed
	// or not, as the replacement brings its own.
	byPath := false
	if err != nil && shell != "" {
		cand := filepath.Join(systemDir, filepath.FromSlash(shell)+".dosz")
		if filepath.IsLocal(filepath.FromSlash(shell)) {
			if _, serr := os.Stat(cand); serr == nil {
				found, err, byPath = cand, nil, true
				status.Step("%s is not in the system directory: replacing the files at %s's paths", rt.Label(), shell)
			}
		}
	}
	if err != nil {
		return err
	}
	if shell == "" {
		rel, err := filepath.Rel(systemDir, found)
		if err != nil {
			return err
		}
		shell = strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
	}

	byLower := make(map[string]string, len(entries))
	for k := range entries {
		byLower[strings.ToLower(k)] = k
	}
	// The files the archive embedded go, if still as they were; a changed
	// file is the archive's own (§13.2).
	for _, f := range rt.Files {
		k, ok := byLower[strings.ToLower(f.Path)]
		if !ok {
			continue
		}
		size, crc, err := entrySum(entries[k])
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		if size == f.Size && fmt.Sprintf("%08x", crc) == f.CRC32 {
			delete(entries, k)
		}
	}
	if byPath {
		zr, err := zip.OpenReader(found)
		if err != nil {
			return fmt.Errorf("%s: %w", found, err)
		}
		defer zr.Close()
		for _, f := range zr.File {
			if strings.HasSuffix(f.Name, "/") || strings.HasSuffix(f.Name, `\`) {
				continue
			}
			if p, err := entryPath(f.Name); err == nil {
				if k, ok := byLower[strings.ToLower(p)]; ok {
					delete(entries, k)
				}
			}
		}
	}
	delete(entries, rtKey)

	for _, s := range startFiles {
		if strings.EqualFold(m.Boot.Exec, `C:\`+s) {
			m.Boot.Exec = "" // what embedding set in place of the shell (§13.2)
		}
	}
	// The shell is named unless the manifest boots something else (an
	// edited manifest's OS image or program), or the caller named one.
	if named || (m.Boot.Exec == "" && m.Boot.OS == "" && m.Boot.Shell == "") {
		m.Boot.Shell = shell
	}
	return nil
}

// findShell is the shell archive under dir whose runtime manifest is rt's
// name and version.
func findShell(dir string, rt *dosruntime.Runtime) (string, error) {
	var found string
	n := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found != "" || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".dosz") {
			return nil
		}
		if n++; n > maxRuntimeScan {
			return fs.SkipAll
		}
		if r, err := dosruntime.ReadShell(p); err == nil && r != nil && r.Name == rt.Name && r.Version == rt.Version {
			found = p
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("%s is not in %s: its files can't be told apart from the archive's own", rt.Label(), dir)
	}
	return found, nil
}

// entryData is the content of e.
func entryData(e build.Entry) ([]byte, error) {
	if e.Source == nil {
		return e.Data, nil
	}
	return e.Source.Decompressed()
}

// entrySum is the size and CRC-32 of e's content.
func entrySum(e build.Entry) (uint64, uint32, error) {
	if e.Source != nil {
		return e.Source.UncompressedSize, e.Source.CRC32, nil
	}
	return uint64(len(e.Data)), crc32.ChecksumIEEE(e.Data), nil
}
