package corkget

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func shell(t *testing.T, version string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create("RUNTIME.TOML")
	fmt.Fprintf(f, "name = \"cork\"\nprovides = [\"win98\", \"cork\"]\nversion = %q\n", version)
	w.Close()
	return b.Bytes()
}

func server(t *testing.T, dosz []byte, sum string) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases":
			fmt.Fprintf(w, `[
 {"tag_name":"v0.1.0","prerelease":true,"assets":[{"name":"Cork.dosz","browser_download_url":"%[1]s/old"},{"name":"SHA256SUMS","browser_download_url":"%[1]s/sums"}]},
 {"tag_name":"v0.1.1","prerelease":true,"assets":[{"name":"Cork.dosz","browser_download_url":"%[1]s/dosz"},{"name":"SHA256SUMS","browser_download_url":"%[1]s/sums"}]},
 {"tag_name":"v0.2.0","draft":true,"assets":[]},
 {"tag_name":"v0.1.2","assets":[{"name":"Cork.dosz","browser_download_url":"%[1]s/dosz"}]}]`, srv.URL)
		case "/dosz":
			w.Write(dosz)
		case "/sums":
			fmt.Fprintf(w, "%s  Cork.dosz\n%s  cork-0.1.1.tar.gz\n", sum, "00")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := APIBase
	APIBase = srv.URL
	t.Cleanup(func() { APIBase = old })
	return srv
}

func sumOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		have, tag string
		want      bool
	}{
		{"0.1.0", "v0.1.1", true}, {"0.1.1", "v0.1.1", false}, {"0.2.0", "v0.1.9", false},
		{"0.9", "v0.10.0", true}, {"0.1", "v0.1.0", false}, {"", "v0.1.0", true},
		{"0.1.0", "junk", false},
	} {
		if got := Newer(c.have, c.tag); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.have, c.tag, got)
		}
	}
}

func TestLatestSkipsDraftsAndIncomplete(t *testing.T) {
	server(t, nil, "")
	r, err := Latest(http.DefaultClient)
	if err != nil || r.Tag != "v0.1.1" || !r.Pre {
		t.Fatalf("Latest = %+v, %v", r, err)
	}
}

func TestInstallReplacesAfterChecks(t *testing.T) {
	good := shell(t, "0.1.1")
	srv := server(t, good, sumOf(good))
	dst := filepath.Join(t.TempDir(), "cork", "Cork.dosz")
	rel := Release{Tag: "v0.1.1", DosURL: srv.URL + "/dosz", SumsURL: srv.URL + "/sums"}
	if err := Install(http.DefaultClient, rel, dst); err != nil {
		t.Fatal(err)
	}
	if v, err := Installed(dst); err != nil || v != "0.1.1" {
		t.Fatalf("Installed = %q, %v", v, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dst), ".Cork-*")); len(left) > 0 {
		t.Fatalf("temp file left: %v", left)
	}
}

func TestInstallKeepsOldOnBadChecksum(t *testing.T) {
	old := shell(t, "0.1.0")
	dst := filepath.Join(t.TempDir(), "Cork.dosz")
	os.WriteFile(dst, old, 0o644)
	srv := server(t, shell(t, "0.1.1"), sumOf([]byte("other")))
	rel := Release{DosURL: srv.URL + "/dosz", SumsURL: srv.URL + "/sums"}
	if err := Install(http.DefaultClient, rel, dst); err == nil {
		t.Fatal("bad checksum accepted")
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, old) {
		t.Fatal("old Cork.dosz was changed")
	}
}

func TestInstallRejectsNonCork(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create("RUNTIME.TOML")
	f.Write([]byte("name = \"other\"\nprovides = [\"win98\"]\n"))
	w.Close()
	srv := server(t, b.Bytes(), sumOf(b.Bytes()))
	dst := filepath.Join(t.TempDir(), "Cork.dosz")
	rel := Release{DosURL: srv.URL + "/dosz", SumsURL: srv.URL + "/sums"}
	if err := Install(http.DefaultClient, rel, dst); err == nil {
		t.Fatal("a non-Cork shell was installed")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("file written")
	}
}
