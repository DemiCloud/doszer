package corkinstall

import (
	"errors"
	"fmt"
	"os"

	"github.com/DemiCloud/cork-install/manifest"
	"github.com/DemiCloud/cork-install/scan"
)

// ErrUnknownInstaller is returned by Scan when the disc's installer is not
// one cork-install can describe (a DOS or own installer): record it instead.
var ErrUnknownInstaller = errors.New("installer not recognised")

// Scan drafts a Cork manifest from the first disc image: it classifies the
// installer (InstallShield, MS CAB, or files loose on the disc) and lists
// the files to copy. Loose forces a loose manifest for a disc that would
// otherwise be unknown.
func Scan(disc string, loose bool) (*manifest.Manifest, *scan.Result, error) {
	img, closeFn, err := openISO(disc)
	if err != nil {
		return nil, nil, err
	}
	defer closeFn()
	res, err := scan.Scan(isoFS{img}, scan.Options{Label: img.Label(), ForceLoose: loose})
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", disc, err)
	}
	if res.Manifest == nil {
		return nil, res, fmt.Errorf("%s: %w (family %s)", disc, ErrUnknownInstaller, res.Family)
	}
	return res.Manifest, res, nil
}

// mergeDisc scans disc n and folds its files into m when it is the same
// kind of installer media (same extractor and archive) as disc 1. A disc
// that does not fit is left out; the returned note says which happened.
func mergeDisc(m *manifest.Manifest, n int, disc string, loose bool) string {
	dm, _, err := Scan(disc, loose)
	if err != nil {
		return fmt.Sprintf("disc %d not used: %v", n, err)
	}
	if dm.Source != m.Source {
		return fmt.Sprintf("disc %d not used: its installer (%s) differs from disc 1 (%s)", n, dm.Source.Extractor, m.Source.Extractor)
	}
	have := map[string]bool{}
	for _, f := range m.File {
		have[manifest.Fold(f.To)] = true
	}
	m.Media = append(m.Media, manifest.Media{Disc: n, Label: dm.Media[0].Label, Identity: dm.Media[0].Identity})
	added, dup := 0, 0
	for _, f := range dm.File {
		if have[manifest.Fold(f.To)] {
			dup++
			continue
		}
		f.Media = n
		m.File = append(m.File, f)
		added++
	}
	return fmt.Sprintf("disc %d: %d files added, %d already on earlier discs", n, added, dup)
}

// RunScan drafts a manifest from o.Discs[0] (see Scan), merges any further
// discs of the same installer, and replays it into o.Out. When keep is not empty the draft is also written there. The
// manifest's own media identity is checked against the disc as usual.
func RunScan(o Options, loose bool, keep string) (*Report, *scan.Result, error) {
	if len(o.Discs) == 0 {
		return nil, nil, errors.New("scan needs a disc image")
	}
	m, res, err := Scan(o.Discs[0], loose)
	if err != nil {
		return nil, res, err
	}
	for i, d := range o.Discs[1:] {
		note := mergeDisc(m, i+2, d, loose)
		res.Notes = append(res.Notes, note)
	}
	if keep != "" {
		f, err := os.OpenFile(keep, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return nil, res, err
		}
		if err := scan.Write(f, m); err != nil {
			f.Close()
			os.Remove(keep)
			return nil, res, err
		}
		if err := f.Close(); err != nil {
			return nil, res, err
		}
	}
	rep, err := replay(m, o)
	return rep, res, err
}
