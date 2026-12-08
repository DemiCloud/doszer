// Package repack implements `doszer repack`: rebuilding an archive from
// nothing but a manifest - no source directory, since none is available
// once an archive already exists. By default that manifest is the one
// already embedded in the archive; ManifestPath substitutes another one
// (e.g. an edited copy), which also lets repack retrofit a manifest onto an
// archive with no embedded one at all. The archive's own entries stand in
// for §6.1's collect step (extract and media identification don't apply:
// whatever they would have produced is already sitting in the archive),
// then the rest of spec §6 runs exactly as it does for `build`.
//
// This is deliberately not scoped to "archives doszer built": an archive's
// content, plus a manifest describing it, is exactly what repack needs to
// apply layout.trim/rewrite and §6.6 text normalization to a legacy archive
// that never went through doszer build at all.
package repack

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/DemiCloud/doszer/internal/build"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/status"
	"github.com/DemiCloud/doszer/internal/zipw"
)

// Options configures a repack.
type Options struct {
	InputPath    string
	OutputPath   string            // defaults to "<name>.dosz" beside InputPath
	ManifestPath string            // use this manifest instead of the archive's embedded one
	OggQuality   int               // libvorbis quality for Ogg audio tracks (build.Options.OggQuality)
	DryRun       bool              // compute and report the plan without writing an archive
	Flatten      bool              // turn on layout.flatten (build.Options.Flatten)
	Strict       bool              // fail if any §11 warning condition occurs
	Add          map[string]string // files to add or replace: path in the archive -> file on disk (an icon, a tool)
	Remove       []string          // files to leave out (case-insensitive paths), before Add and [[file]]

	Unembed    bool              // take out the runtime the archive contains and name its shell again (§13.2)
	Shell      string            // name this shell (as boot.shell has it), replacing the runtime the archive contains; with Embed, embed it
	Embed      *build.Embed      // include the shell the manifest names (spec §13.2)
	SystemDir  string            // where the manifest's shell or OS image is looked up, for its runtime's [machine] (§13.3)
	Provenance *build.Provenance // recorded in the archive comment, if set (§8.4)
}

// Run reads opts.InputPath's manifest - opts.ManifestPath if set, else the
// archive's embedded one - treats the archive's own entries as the
// collected build, and runs §6.2 onward (build.Repack).
func Run(opts Options) (*build.Result, error) {
	status.Step("Reading %s", filepath.Base(opts.InputPath))
	r, err := zip.OpenReader(opts.InputPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", opts.InputPath, err)
	}
	// Closed before the output is renamed into place too (BeforeRename):
	// on Windows an open file can't be replaced, and the output may be
	// the input itself.
	var closeOnce sync.Once
	closeInput := func() { closeOnce.Do(func() { r.Close() }) }
	defer closeInput()

	var mf *zip.File
	entries := make(map[string]build.Entry, len(r.File))
	from := make(map[string]string, len(r.File)) // entry path -> name in the archive
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "/") || strings.HasSuffix(f.Name, `\`) {
			continue // a directory entry: §8.2 allows none
		}
		name, err := entryPath(f.Name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", opts.InputPath, err)
		}
		if other, dup := from[name]; dup {
			return nil, fmt.Errorf("%s: entries %q and %q are both %s", opts.InputPath, other, f.Name, name)
		}
		from[name] = f.Name
		if strings.EqualFold(name, manifest.FileName) {
			mf = f
			continue
		}
		// Deferred: an entry the pipeline never reads or changes is copied
		// through in its already-compressed form by writeArchive, rather
		// than being decompressed here and recompressed there - repack's
		// main cost on an archive most of whose content a given run leaves
		// untouched.
		entries[name] = build.Entry{Source: rawSource(f), Modified: zipw.DOSModified(&f.FileHeader)}
	}

	defaultName := strings.TrimSuffix(filepath.Base(opts.InputPath), filepath.Ext(opts.InputPath))

	var data []byte
	manifestSource := opts.InputPath + "'s embedded " + manifest.FileName
	if opts.ManifestPath != "" {
		manifestSource = opts.ManifestPath
		data, err = manifest.ReadFile(opts.ManifestPath)
		if err != nil {
			return nil, err
		}
	} else {
		if mf == nil {
			return nil, fmt.Errorf("%s: missing %s (§8.3)", opts.InputPath, manifest.FileName)
		}
		data, err = manifest.ReadZip(mf)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", opts.InputPath, manifest.FileName, err)
		}
	}

	m, err := manifest.Parse(data, defaultName)
	if err != nil {
		return nil, fmt.Errorf("%s is invalid: %w", manifestSource, err)
	}

	// The layout the archive's own manifest records was applied when it
	// was built: its rules finding nothing more to do is expected.
	var applied *manifest.Layout
	if mf != nil {
		if own, err := manifest.ReadZip(mf); err == nil {
			if em, err := manifest.Parse(own, defaultName); err == nil {
				applied = &em.Layout
			}
		}
	}

	if opts.Unembed || opts.Shell != "" {
		if err := dropRuntime(entries, m, opts.Shell, opts.SystemDir); err != nil {
			return nil, fmt.Errorf("%s: %w", opts.InputPath, err)
		}
	}

	for _, p := range opts.Remove {
		p = strings.TrimSuffix(strings.ReplaceAll(p, `\`, "/"), "/")
		for q := range entries {
			// A file, or everything under a folder.
			if strings.EqualFold(q, p) || (len(q) > len(p) && q[len(p)] == '/' && strings.EqualFold(q[:len(p)], p)) {
				delete(entries, q)
			}
		}
	}

	// Added files replace an entry at the same path, before [[file]]
	// entries, which still win.
	for p, src := range opts.Add {
		if err := manifest.CheckPath(p); err != nil {
			return nil, fmt.Errorf("--add %s: %w", p, err)
		}
		// A regular file: a device (CON) or a pipe would block reading.
		if fi, err := os.Stat(src); err != nil {
			return nil, fmt.Errorf("--add %s: %w", p, err)
		} else if !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("--add %s: %s is not a file", p, src)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return nil, fmt.Errorf("--add %s: %w", p, err)
		}
		mod := build.Epoch
		if fi, err := os.Stat(src); err == nil {
			mod = fi.ModTime()
		}
		for q := range entries {
			if strings.EqualFold(q, p) {
				delete(entries, q)
			}
		}
		entries[p] = build.Entry{Data: data, Modified: mod}
	}

	// §6.1's final layering step: [[file]] entries replace a collected
	// file at the same path (case-insensitively, §2), same as build's
	// collect(). A [[file]] entry has no source of its own, so it gets the
	// fixed epoch (§8.2).
	for _, f := range m.File {
		for p := range entries {
			if strings.EqualFold(p, f.Path) {
				delete(entries, p)
			}
		}
		entries[f.Path] = build.Entry{Data: []byte(*f.Text), Modified: build.Epoch}
	}

	// Beside the input, never relative to the working directory: the
	// name comes from the archive.
	out := opts.OutputPath
	if out == "" {
		out = filepath.Join(filepath.Dir(opts.InputPath), m.Name+".dosz")
	}
	return build.Repack(entries, m, build.Options{
		OutputPath:   out,
		DryRun:       opts.DryRun,
		Strict:       opts.Strict,
		OggQuality:   opts.OggQuality,
		Flatten:      opts.Flatten,
		Applied:      applied,
		Provenance:   opts.Provenance,
		Embed:        opts.Embed,
		SystemDir:    opts.SystemDir,
		BeforeRename: closeInput,
	})
}

// entryPath is an archive entry's name as a path §2 allows (§8.2): a
// legacy archive's "GAME\X.TXT" (written by some Windows tools),
// "./GAME/X.TXT" or "GAME//X.TXT" is GAME/X.TXT. A name that leaves the
// archive ("../X") is an error.
func entryPath(name string) (string, error) {
	p := path.Clean("/" + strings.ReplaceAll(name, `\`, "/"))
	if p == "/" || strings.HasPrefix(path.Clean(strings.ReplaceAll(name, `\`, "/")), "../") {
		return "", fmt.Errorf("entry %q: not a file path within the archive", name)
	}
	return strings.TrimPrefix(p, "/"), nil
}

func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// rawSource wraps f as a build.RawSource, deferring decompression until
// the pipeline actually needs f's content.
func rawSource(f *zip.File) *build.RawSource {
	return &build.RawSource{
		Method:           f.Method,
		CRC32:            f.CRC32,
		CompressedSize:   f.CompressedSize64,
		UncompressedSize: f.UncompressedSize64,
		Decompressed:     func() ([]byte, error) { return readEntry(f) },
		Open:             f.Open,
		Raw:              f.OpenRaw,
	}
}
