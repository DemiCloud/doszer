package dump

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/DemiCloud/doszer/internal/interrupt"
	"github.com/DemiCloud/doszer/internal/redump"
)

// Import copies a disc image (a CUE sheet and its files, in any layout,
// or a zip holding them) into dir exactly as Run would have dumped the same disc: disc<N>.cue
// and one raw file per track in Redump's layout (redump.OpenImage), so
// everything after it - the Redump check, init, build - is the same, and
// a verified image builds the same archive as a verified dump. The image
// itself is left as it is. offset is the drive read offset, in samples,
// that the image's audio wasn't corrected for (redump.OpenImage).
//
// An identical image already in dir (the same CUE sheet and track bytes,
// as an earlier import of it wrote them) is reused, not copied again as
// the next disc: retrying an Import that failed at a later step keeps
// one disc.
func Import(image, dir string, offset int) (*Result, error) {
	img, err := redump.OpenImage(image, offset)
	if err != nil {
		return nil, err
	}
	defer img.Close()
	tracks := img.Tracks
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if name, ok, err := importedAs(dir, tracks); err != nil {
		return nil, err
	} else if ok {
		res := &Result{Cue: filepath.Join(dir, name+".cue"), Reused: true}
		for _, t := range tracks {
			res.Tracks = append(res.Tracks, filepath.Join(dir, redump.TrackFileName(name, t.Number, len(tracks))))
		}
		return res, nil
	}
	name := nextName(dir)
	res := &Result{}
	var written []string
	fail := func(err error) (*Result, error) {
		for _, p := range written {
			os.Remove(p)
		}
		return nil, err
	}
	for _, t := range tracks {
		p := filepath.Join(dir, redump.TrackFileName(name, t.Number, len(tracks)))
		if err := copyTrack(t, p); err != nil {
			return fail(err)
		}
		written = append(written, p)
		res.Tracks = append(res.Tracks, p)
	}
	res.Cue = filepath.Join(dir, name+".cue")
	if err := writeNew(res.Cue, func(w io.Writer) error {
		_, err := w.Write(redump.FormatImage(name, tracks))
		return err
	}); err != nil {
		return fail(err)
	}
	written = append(written, res.Cue)
	// What was written must read back as an image, or it isn't left to
	// count as imported next time.
	back, err := redump.OpenImage(res.Cue, 0)
	if err != nil {
		return fail(fmt.Errorf("%s: imported image doesn't read back: %w", res.Cue, err))
	}
	back.Close()
	return res, nil
}

// importedAs is the disc<N> in dir holding exactly these tracks, if one
// does.
func importedAs(dir string, tracks []redump.ImageTrack) (string, bool, error) {
	cues, err := filepath.Glob(filepath.Join(dir, "disc*.cue"))
	if err != nil {
		return "", false, err
	}
	sort.Strings(cues)
	for _, cue := range cues {
		name := strings.TrimSuffix(filepath.Base(cue), ".cue")
		text, err := os.ReadFile(cue)
		if err != nil || !bytes.Equal(text, redump.FormatImage(name, tracks)) {
			continue
		}
		same := true
		for _, t := range tracks {
			p := filepath.Join(dir, redump.TrackFileName(name, t.Number, len(tracks)))
			if fi, err := os.Stat(p); err != nil || fi.Size() != t.Size {
				same = false
				break
			}
		}
		for _, t := range tracks {
			if !same {
				break
			}
			rc, err := t.Open()
			if err != nil {
				return "", false, err
			}
			same, err = sameContent(filepath.Join(dir, redump.TrackFileName(name, t.Number, len(tracks))), rc)
			rc.Close()
			if err != nil {
				return "", false, err
			}
		}
		if same {
			return name, true, nil
		}
	}
	return "", false, nil
}

// sameContent reports whether file path holds exactly r's bytes.
func sameContent(path string, r io.Reader) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	a, b := make([]byte, 1<<20), make([]byte, 1<<20)
	for {
		n, errA := io.ReadFull(r, a)
		m, errB := io.ReadFull(f, b[:max(n, 1)])
		if n != m || !bytes.Equal(a[:n], b[:m]) {
			return false, nil
		}
		if errA == io.EOF || errA == io.ErrUnexpectedEOF {
			// r ended: the file must end too.
			k, _ := f.Read(b[:1])
			return k == 0, nil
		}
		if errA != nil {
			return false, errA
		}
		if errB != nil {
			return false, nil
		}
	}
}

func copyTrack(t redump.ImageTrack, dst string) error {
	rc, err := t.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeNew(dst, func(w io.Writer) error {
		n, err := io.Copy(w, rc)
		if err == nil && n != t.Size {
			err = fmt.Errorf("track %d: read %d of %d bytes", t.Number, n, t.Size)
		}
		return err
	})
}

// writeNew writes a file that mustn't exist yet, through a temporary file
// beside it, so an interrupted import leaves nothing half-written.
func writeNew(dst string, write func(io.Writer) error) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s already exists", dst)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".doszer-import-*")
	if err != nil {
		return err
	}
	defer interrupt.Remove(tmp.Name())()
	err = write(tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
