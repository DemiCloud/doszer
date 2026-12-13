// Package corkget installs and updates the Cork runtime shell from its
// GitHub releases: the newest release's Cork.dosz, checked against the
// release's SHA256SUMS before it replaces anything.
package corkget

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DemiCloud/doszer/internal/install"
	"github.com/DemiCloud/doszer/internal/runtime"
)

// Repo is the GitHub repository Cork is released from.
const Repo = "DemiCloud/Cork"

// Asset and Sums are the release files used.
const (
	Asset = "Cork.dosz"
	Sums  = "SHA256SUMS"
)

// Rel is where Cork.dosz goes, below the system directory.
const Rel = "cork/Cork.dosz"

// APIBase is the GitHub API root; tests point it at a local server.
var APIBase = "https://api.github.com"

// UserAgent identifies doszer's requests.
var UserAgent = "doszer"

const maxShell = 64 << 20

// Release is a Cork release that has what is installed.
type Release struct {
	Tag     string
	Pre     bool
	DosURL  string
	SumsURL string
}

// Client is the HTTP client used.
func Client() *http.Client { return &http.Client{Timeout: 2 * time.Minute} }

func get(c *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

// Latest finds the newest release, prereleases included, that has both
// Cork.dosz and SHA256SUMS.
func Latest(c *http.Client) (Release, error) {
	resp, err := get(c, APIBase+"/repos/"+Repo+"/releases?per_page=20")
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	var rels []struct {
		Tag    string `json:"tag_name"`
		Draft  bool   `json:"draft"`
		Pre    bool   `json:"prerelease"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rels); err != nil {
		return Release{}, fmt.Errorf("releases: %w", err)
	}
	var best Release
	for _, r := range rels {
		if r.Draft {
			continue
		}
		c := Release{Tag: r.Tag, Pre: r.Pre}
		for _, a := range r.Assets {
			switch a.Name {
			case Asset:
				c.DosURL = a.URL
			case Sums:
				c.SumsURL = a.URL
			}
		}
		if c.DosURL == "" || c.SumsURL == "" {
			continue
		}
		if best.Tag == "" || Newer(best.Tag, c.Tag) {
			best = c
		}
	}
	if best.Tag == "" {
		return Release{}, errors.New("no Cork release with " + Asset + " and " + Sums)
	}
	return best, nil
}

// version splits "v1.2.3-rc1" into its numbers.
func version(s string) []int {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "-")
	var n []int
	for _, p := range strings.Split(s, ".") {
		v, err := strconv.Atoi(p)
		if err != nil {
			return n
		}
		n = append(n, v)
	}
	return n
}

// Newer reports whether release tag is later than version installed. An
// installed version that does not read as numbers is always older.
func Newer(installed, tag string) bool {
	a, b := version(installed), version(tag)
	if len(b) == 0 {
		return false
	}
	if len(a) == 0 {
		return true
	}
	for len(a) < len(b) {
		a = append(a, 0)
	}
	for len(b) < len(a) {
		b = append(b, 0)
	}
	return slices.Compare(b, a) > 0
}

// Installed is the version of the Cork shell at path: "" when it has none,
// an error when there is no readable Cork there.
func Installed(path string) (string, error) {
	r, err := runtime.ReadShell(path)
	if err != nil {
		return "", err
	}
	if r == nil || !slices.Contains(r.Provides, "cork") {
		return "", errors.New("not a Cork runtime")
	}
	return r.Version, nil
}

// Install downloads rel into dst: checked against the release's checksum
// and read back as a Cork runtime before it replaces dst.
func Install(c *http.Client, rel Release, dst string) error {
	sums, err := get(c, rel.SumsURL)
	if err != nil {
		return err
	}
	text, err := io.ReadAll(io.LimitReader(sums.Body, 1<<20))
	sums.Body.Close()
	if err != nil {
		return err
	}
	want := ""
	for _, l := range strings.Split(string(text), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == Asset {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return errors.New(Sums + " has no " + Asset)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	resp, err := get(c, rel.DosURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	part, err := os.CreateTemp(filepath.Dir(dst), ".Cork-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(part.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(part, h), io.LimitReader(resp.Body, maxShell+1))
	if cerr := part.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n > maxShell {
		return errors.New(Asset + ": too large")
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s: checksum %s, release says %s", Asset, got, want)
	}
	if _, err := Installed(part.Name()); err != nil {
		return fmt.Errorf("%s: %w", Asset, err)
	}
	return os.Rename(part.Name(), dst)
}

// Find is the path of the Cork shell in systemDir, wherever it sits; where
// one would go (Rel) when there is none.
func Find(systemDir string) (path string, found bool) {
	for _, f := range install.SystemFiles(systemDir) {
		if f.Shell && f.Runtime != nil && slices.Contains(f.Runtime.Provides, "cork") {
			return filepath.Join(systemDir, filepath.FromSlash(f.File)), true
		}
	}
	return filepath.Join(systemDir, filepath.FromSlash(Rel)), false
}
