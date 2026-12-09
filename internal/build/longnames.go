package build

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/DemiCloud/cork-pack/namemap"

	"github.com/DemiCloud/doszer/internal/manifest"
	dosruntime "github.com/DemiCloud/doszer/internal/runtime"
)

// namesMapPath is Cork's name map in the archive (§13.4).
const namesMapPath = "CORK/NAMES.MAP"

// maxNamesMap caps the name map read from content.
const maxNamesMap = 32 << 20

// earlyRuntime is the runtime the archive will have, known before the
// build changes any file: the shell Embed includes, else the runtime the
// content already embeds, else the shell or image the manifest names. nil
// when there is none or it cannot be read.
func earlyRuntime(fs *fileSet, m *manifest.Manifest, opts Options) *dosruntime.Runtime {
	if opts.Embed != nil {
		p, err := shellPath(m, opts.Embed)
		if err != nil {
			return nil
		}
		rt, _ := dosruntime.ReadShell(p)
		return rt
	}
	if m.Boot.Shell == "" {
		if rt := archiveRuntime(fs); rt != nil {
			return rt
		}
	}
	return findRuntime(opts.SystemDir, m)
}

func wantsCorkNames(rt *dosruntime.Runtime) bool {
	return rt != nil && rt.LongNames == dosruntime.CorkNames
}

// moveAll renames files of fs: from path to path, all or none.
func moveAll(fs *fileSet, moves map[string]string) error {
	targets := map[string]string{}
	for from, to := range moves {
		if err := manifest.CheckPath(to); err != nil {
			return fmt.Errorf("%s: %w", from, err)
		}
		key := strings.ToLower(to)
		if other, dup := targets[key]; dup {
			return fmt.Errorf("%s and %s are both %s", other, from, to)
		}
		targets[key] = from
		if have, taken := fs.canonical(to); taken {
			if _, moving := moves[have]; !moving {
				return fmt.Errorf("%s would be named %s, which the archive has", from, to)
			}
		}
	}
	entries := map[string]*fileEntry{}
	for from := range moves {
		e, _ := fs.get(from)
		entries[from] = e
		fs.delete(from)
	}
	for from, to := range moves {
		fs.set(to, entries[from])
	}
	return nil
}

// restoreLongNames undoes packLongNames on content that has a name map: the
// paths the map lists, or lies under one it lists, get their long names
// back and the map goes (§13.4 step 1).
func restoreLongNames(fs *fileSet) error {
	e, ok := fs.get(namesMapPath)
	if !ok {
		return nil
	}
	if n, err := e.size(); err != nil || n > maxNamesMap {
		return fmt.Errorf("%s: unreadable or larger than %d bytes", namesMapPath, maxNamesMap)
	}
	data, err := e.peek()
	if err != nil {
		return fmt.Errorf("%s: %w", namesMapPath, err)
	}
	nm, err := namemap.Read(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%s: %w", namesMapPath, err)
	}
	fs.delete(namesMapPath)
	moves := map[string]string{}
	for _, p := range fs.paths() {
		long := strings.ReplaceAll(nm.LongPath(strings.ReplaceAll(p, "/", `\`)), `\`, "/")
		if long != p {
			moves[p] = long
		}
	}
	if err := moveAll(fs, moves); err != nil {
		return fmt.Errorf("%s: %w", namesMapPath, err)
	}
	return nil
}

// ownRootFiles are the root files the build writes itself (§6.8) and the
// runtime's record (§13.4 step 2); they keep their names.
var ownRootFiles = []string{"AUTOBOOT.DBP", "DOS.YML", "PADMAP.DBP", "DOSZ.ICO", "DOSZ.TOML", "RUNTIME.TOML"}

// packLongNames gives the files of fs short names and writes the map
// (§13.4 steps 2 and 3). The files a runtime embedded keep theirs. It
// returns how many files were renamed.
func packLongNames(fs *fileSet, embedded *dosruntime.Runtime) (int, error) {
	keep := map[string]bool{}
	if embedded != nil {
		for _, f := range embedded.Files {
			keep[strings.ToLower(f.Path)] = true
		}
	}
	var files [][]string // path components
	for _, p := range fs.paths() {
		up := strings.ToUpper(p)
		switch {
		case keep[strings.ToLower(p)], slices.Contains(ownRootFiles, up):
			continue
		case !strings.Contains(p, "/") && strings.HasSuffix(up, ".PARENT"):
			continue
		}
		files = append(files, strings.Split(p, "/"))
	}
	// Component by component, the order Pack walks a tree in, so the same
	// content gets the same names.
	slices.SortFunc(files, slices.Compare[[]string])
	n := namemap.NewNamer()
	moves := map[string]string{}
	for _, c := range files {
		from := strings.Join(c, "/")
		to := strings.ReplaceAll(n.Add(strings.Join(c, `\`), false), `\`, "/")
		if to != from {
			moves[from] = to
		}
	}
	var buf bytes.Buffer
	if _, err := n.Map().WriteTo(&buf); err != nil {
		return 0, err
	}
	if err := moveAll(fs, moves); err != nil {
		return 0, err
	}
	if len(moves) > 0 && buf.Len() > len("CORK-NAMES 1\r\n") {
		if _, taken := fs.get(namesMapPath); taken {
			return 0, fmt.Errorf("the archive already has %s", namesMapPath)
		}
		fs.set(namesMapPath, dataEntry(buf.Bytes(), Epoch))
	}
	return len(moves), nil
}
