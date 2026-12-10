package runtime

import (
	"fmt"
	"strings"
	"testing"
)

const h1 = "0123456789abcdef0123456789abcdef01234567"

const goodRecipe = `
name = "X"
provides = ["win98"]
[[source.media]]
id = "cd"
label = "Example CD"
files = [{ path = "WIN98/SETUP.EXE", sha1 = "` + h1 + `" }]
[[install.ask]]
name = "key"
secret = true
[[install.step]]
do = "boot"
media = "cd"
[[install.step]]
do = "copy"
media = "cd"
from = "WIN98"
to = "WIN98"
[[install.step]]
do = "answers"
file = "MSBATCH.INF"
format = "msbatch"
set = { ProductKey = "${key}" }
[[install.step]]
do = "setup"
command = "WIN98/SETUP.EXE"
args = ["/IW"]
[[install.step]]
do = "shutdown"
`

func TestParseRecipe(t *testing.T) {
	tests := []struct {
		name, in, err string
	}{
		{"ok", goodRecipe, ""},
		{"image", "[image]\nsha1 = \"" + h1 + "\"\n", ""},
		{"none", "name = \"X\"\n", ""},
		{"bad image hash", "[image]\nsha1 = \"abc\"\n", "image: sha1"},
		{"image and install", "[image]\nsha1 = \"" + h1 + "\"\n[[install.step]]\ndo = \"shutdown\"\n", "exclusive"},
		{"unknown step", "[[install.step]]\ndo = \"format\"\n", "not a step kind"},
		{"no steps", "[install]\n", "at least one step"},
		{"unknown media", "[[install.step]]\ndo = \"copy\"\nmedia = \"nope\"\nfrom = \"A\"\nto = \"B\"\n", "not a source.media id"},
		{"unknown ask", "[[install.step]]\ndo = \"answers\"\nfile = \"A.INF\"\nformat = \"msbatch\"\nset = { K = \"${x}\" }\n", "not an install.ask"},
		{"bad format", "[[install.step]]\ndo = \"answers\"\nfile = \"A.INF\"\nformat = \"ini\"\n", "not defined"},
		{"traversal", "[[source.media]]\nid = \"a\"\nfiles = [{ path = \"../x\", sha1 = \"" + h1 + "\" }]\n[[install.step]]\ndo = \"shutdown\"\n", "file path"},
		{"bad file hash", "[[source.media]]\nid = \"a\"\nfiles = [{ path = \"x\", sha1 = \"ZZ\" }]\n[[install.step]]\ndo = \"shutdown\"\n", "sha1 is not"},
		{"duplicate media", "[[source.media]]\nid = \"a\"\nfiles = [{ path = \"x\", sha1 = \"" + h1 + "\" }]\n[[source.media]]\nid = \"a\"\nfiles = [{ path = \"x\", sha1 = \"" + h1 + "\" }]\n[[install.step]]\ndo = \"shutdown\"\n", "twice"},
		{"duplicate ask", "[[install.ask]]\nname = \"k\"\n[[install.ask]]\nname = \"k\"\n[[install.step]]\ndo = \"shutdown\"\n", "twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseRecipe([]byte(tt.in))
			switch {
			case tt.err == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)):
				t.Fatalf("error %v, want %q", err, tt.err)
			}
		})
	}
}

func TestParseRecipeReportsAll(t *testing.T) {
	_, err := ParseRecipe([]byte("[[install.step]]\ndo = \"x\"\n[[install.step]]\ndo = \"y\"\n"))
	if err == nil || strings.Count(err.Error(), "not a step kind") != 2 {
		t.Fatalf("want both errors, got %v", err)
	}
}

const testKey = "AAAAA-BBBBB-CCCCC-DDDDD-EEEEE"

func params() Params {
	return Params{ProductKey: testKey, UserName: "Alice", Organization: "Example", ComputerName: "EXAMPLE-PC", TimeZone: "Pacific"}
}

func TestMSBatch(t *testing.T) {
	out, err := MSBatch(params())
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"[BatchSetup]\r\n", `ProductKey="` + testKey + `"`, `Name="Alice"`, `ComputerName="EXAMPLE-PC"`, `TimeZone="Pacific"`, "Express=1", "SHExitWindowsEx"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\n") || !strings.HasSuffix(s, "\r\n") {
		t.Error("not CRLF throughout")
	}
}

func TestParamsValidate(t *testing.T) {
	tests := []struct {
		name   string
		mut    func(*Params)
		wantIn string
	}{
		{"ok", func(*Params) {}, ""},
		{"bad key", func(p *Params) { p.ProductKey = "SECRET-KEY" }, "product key"},
		{"quote in name", func(p *Params) { p.UserName = `Al"ice` }, "user name"},
		{"newline in org", func(p *Params) { p.Organization = "A\r\n[Setup]" }, "organization"},
		{"long computer", func(p *Params) { p.ComputerName = "ABCDEFGHIJKLMNOP" }, "computer name"},
		{"bad drive", func(p *Params) { p.CDDrive = "C" }, "CD drive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := params()
			tt.mut(&p)
			err := p.Validate()
			if tt.wantIn == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantIn) {
				t.Fatalf("error %v, want %q", err, tt.wantIn)
			}
			if strings.Contains(err.Error(), p.ProductKey) && p.ProductKey != "" {
				t.Error("error leaks the product key")
			}
			if _, err := MSBatch(p); err == nil {
				t.Error("MSBatch accepted invalid params")
			}
		})
	}
}

func TestParamsNeverFormatsKey(t *testing.T) {
	p := params()
	for _, s := range []string{fmt.Sprint(p), fmt.Sprintf("%v", p), fmt.Sprintf("%+v", p), fmt.Sprintf("%#v", p)} {
		if strings.Contains(s, testKey) {
			t.Errorf("formatted Params leaks the key: %s", s)
		}
	}
}

func TestBootScripts(t *testing.T) {
	cfg, auto, err := BootScripts("")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), "OAKCDROM.SYS") || !strings.HasSuffix(string(cfg), "\r\n") {
		t.Errorf("config: %q", cfg)
	}
	for _, want := range []string{`XCOPY.EXE D:\WIN98 C:\WIN98\ /E /I /Y`, `SETUP.EXE C:\MSBATCH.INF /IW /IE /IS /ID`} {
		if !strings.Contains(string(auto), want) {
			t.Errorf("autoexec missing %q: %q", want, auto)
		}
	}
	if _, auto, _ := BootScripts("E"); !strings.Contains(string(auto), `E:\WIN98`) {
		t.Error("drive letter not used")
	}
	if _, _, err := BootScripts("C"); err == nil {
		t.Error("accepted drive C")
	}
}
