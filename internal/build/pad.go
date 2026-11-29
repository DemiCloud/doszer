package build

import (
	"strings"

	"github.com/DemiCloud/doszer/internal/manifest"
)

// padBlock is what DOSZ.TOML (§8.3) and DOS.YML (§6.8.3) are padded to a
// multiple of: DOSBox Pure names an OS image game's D: save after the
// sizes of the files D: shows and lays the disk out from them, so a
// manifest edit that keeps the padded size keeps the save applying.
const padBlock = 4096

// pad appends a padding line - "#", spaces, nl - making data's size a
// multiple of padBlock; a whole block more when the line wouldn't fit.
func pad(data []byte, nl string) []byte {
	r := (padBlock - len(data)%padBlock) % padBlock
	if r == 0 {
		return data
	}
	if r < 1+len(nl) {
		r += padBlock
	}
	return append(data, []byte("#"+strings.Repeat(" ", r-1-len(nl))+nl)...)
}

// EmbeddedManifest is m as an archive embeds it (§8.3): re-serialized
// with the effective name, padded. Its size against the archive's
// DOSZ.TOML tells whether an edit keeps D:'s files (and saves) as they
// are.
func EmbeddedManifest(m *manifest.Manifest, name string) ([]byte, error) {
	return effectiveManifest(m, name)
}
