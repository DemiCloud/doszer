package install

import (
	"os"
	"testing"

	"github.com/DemiCloud/doszer/internal/manifest"
)

// TestProbeSession writes the unattended session archive for the source in
// DOSZER_PROBE_SOURCE to DOSZER_PROBE_OUT, to be played with the libretro
// probe (DOSZER_PROBE_CONTENT) and its screenshots. Skipped otherwise.
func TestProbeSession(t *testing.T) {
	src, out := os.Getenv("DOSZER_PROBE_SOURCE"), os.Getenv("DOSZER_PROBE_OUT")
	if src == "" || out == "" {
		t.Skip("DOSZER_PROBE_SOURCE and DOSZER_PROBE_OUT not set")
	}
	m, err := manifest.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Prepare(src, m, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, err := os.ReadFile(s.Content)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
