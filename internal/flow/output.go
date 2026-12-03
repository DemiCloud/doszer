package flow

import (
	"fmt"
	"path/filepath"

	"github.com/DemiCloud/doszer/internal/config"
	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/manifest"
	"github.com/DemiCloud/doszer/internal/repack"
)

// Output is where a game's archive (file: NAME.dosz or NAME.dosp) is
// built: in root itself, or, with a subfolder per system, in system's
// (install.Systems) under l.
func Output(root string, l config.Layout, system, file string) string {
	return filepath.Join(root, l.Folder(system), file)
}

// SourceSystem is the system (install.Systems) the game in source runs
// on, from its manifest's boot.shell and boot.os (and what they declare
// they provide, when found in systemDir).
func SourceSystem(source, systemDir string) (string, error) {
	m, err := manifest.Load(source)
	if err != nil {
		return "", fmt.Errorf("%s: its system decides its folder: %w", source, err)
	}
	return install.SystemOfIn(systemDir, m.Boot.Shell, m.Boot.OS), nil
}

// ArchiveSystem is SourceSystem for an archive, from its embedded
// manifest.
func ArchiveSystem(path, systemDir string) (string, error) {
	data, _, err := repack.EmbeddedManifest(path)
	if err != nil {
		return "", fmt.Errorf("%s: its system decides its folder: %w", path, err)
	}
	m, err := manifest.Parse(data, "")
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return install.SystemOfIn(systemDir, m.Boot.Shell, m.Boot.OS), nil
}
