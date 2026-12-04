package install

import (
	"archive/zip"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/runlog"
)

// What of the guest's own writes a run keeps: a guest that dies often
// says why in a file it wrote (a DOS extender's dump, a game's log),
// which lands in the session's save and is gone from the run's view.
const (
	guestFileMax  = 1 << 20 // bytes of one file kept
	guestTotalMax = 8 << 20 // bytes of all
	guestFilesMax = 200     // files listed
)

// zipEntries maps each file in the zip at name to its CRC and size, as
// of now; nil if there is no such zip.
func zipEntries(name string) map[string][2]uint32 {
	r, err := zip.OpenReader(name)
	if err != nil {
		return nil
	}
	defer r.Close()
	m := map[string][2]uint32{}
	for _, f := range r.File {
		if !f.FileInfo().IsDir() {
			m[f.Name] = [2]uint32{f.CRC32, uint32(f.UncompressedSize64)}
		}
	}
	return m
}

// guestName makes a name from the guest's zip safe to put under the
// run's folder: "guest/" and the name's parts, with anything but
// letters, digits and . _ - + ( ) $ and space turned into "_". "" if
// nothing is left.
func guestName(name string) string {
	var parts []string
	for _, p := range strings.Split(strings.ReplaceAll(name, "\\", "/"), "/") {
		p = strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
				strings.ContainsRune("._-+()$ ", r):
				return r
			}
			return '_'
		}, p)
		p = strings.Trim(p, " .")
		if p == "" {
			continue
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return ""
	}
	return "guest/" + path.Join(parts...)
}

// keepGuestChanges copies what the session wrote into the zip at name
// (anything new or different from before, see zipEntries) into the run's
// folder under guest/, smallest first within the caps, and says what it
// left out. It does nothing unless a run is being recorded.
func keepGuestChanges(name string, before map[string][2]uint32) {
	if !runlog.Active() {
		return
	}
	r, err := zip.OpenReader(name)
	if err != nil {
		return
	}
	defer r.Close()
	var changed []*zip.File
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if b, ok := before[f.Name]; !ok || b != [2]uint32{f.CRC32, uint32(f.UncompressedSize64)} {
			changed = append(changed, f)
		}
	}
	if len(changed) == 0 {
		return
	}
	sort.SliceStable(changed, func(i, j int) bool { return changed[i].UncompressedSize64 < changed[j].UncompressedSize64 })
	var kept, total int
	var left []string
	var list strings.Builder
	for _, f := range changed {
		dst := guestName(f.Name)
		if dst == "" || len(changed[:kept]) >= guestFilesMax || f.UncompressedSize64 > guestFileMax || total+int(f.UncompressedSize64) > guestTotalMax {
			left = append(left, fmt.Sprintf("%s (%d bytes)", f.Name, f.UncompressedSize64))
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, guestFileMax+1))
		rc.Close()
		if err != nil || len(data) > guestFileMax {
			continue
		}
		runlog.AttachAt(dst, data)
		fmt.Fprintf(&list, "%8d  %s\n", len(data), f.Name)
		kept++
		total += len(data)
	}
	runlog.Logf("the guest wrote %d files to the save: %d kept under guest/", len(changed), kept)
	if len(left) > 0 {
		list.WriteString("\nleft out:\n")
		for _, l := range left {
			list.WriteString("  " + l + "\n")
		}
	}
	runlog.Attach("guest-files.txt", []byte(list.String()))
}
