// Command sbom adds the programs doszer embeds to a release binary's
// CycloneDX SBOM, run by `make release` (SBOM_EXTRA) per binary.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/DemiCloud/DemiBase/bom"
	"github.com/DemiCloud/doszer/internal/builtin"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: sbom GOOS GOARCH FILE.cdx.json")
		os.Exit(2)
	}
	goos, goarch, file := os.Args[1], os.Args[2], os.Args[3]
	comps := builtin.ProgramsIn(goos, os.DirFS(filepath.Join("internal", "builtin", "data", goos+"_"+goarch)))
	if err := bom.AddToCycloneDX(file, comps...); err != nil {
		fmt.Fprintln(os.Stderr, "sbom:", err)
		os.Exit(1)
	}
}
