package corkinstall

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/DemiCloud/cork-install/manifest"
	"github.com/DemiCloud/cork-install/regedit"

	"github.com/DemiCloud/doszer/internal/w9xreg"
)

func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// corkValue is what the replayer's INSTALL.REG holds for r, as w9xreg
// stores it.
func corkValue(r manifest.Reg) *w9xreg.Value {
	name := r.Name
	if name == "@" {
		name = ""
	}
	v := &w9xreg.Value{Name: name}
	switch r.Type {
	case "string":
		v.Type, v.Data = w9xreg.TypeSZ, append([]byte(r.Value.(string)), 0)
	case "dword":
		v.Type, v.Data = w9xreg.TypeDWORD, binary.LittleEndian.AppendUint32(nil, uint32(r.Value.(int64)))
	case "binary":
		v.Type = w9xreg.TypeBinary
		v.Data, _ = hex.DecodeString(r.Value.(string))
	case "expand_string":
		v.Type, v.Data = w9xreg.TypeExpandSZ, append([]byte(r.Value.(string)), 0)
	case "multi_string":
		v.Type = w9xreg.TypeMultiSZ
		for _, s := range r.Value.([]string) {
			v.Data = append(append(v.Data, s...), 0)
		}
		v.Data = append(v.Data, 0)
	}
	return v
}

// viaWriteReg is regs written by w9xreg.WriteReg, the reference, in the
// order the replayer's rules give: keys, then values, by folded name, the
// default value first; a key spelt as its first entry spells it.
func viaWriteReg(t *testing.T, regs []manifest.Reg) []byte {
	type item struct {
		key, name string
		r         manifest.Reg
	}
	var items []item
	spell := map[string]string{}
	for _, r := range regs {
		n := r.Name
		if n == "@" {
			n = ""
		}
		k := fold(r.Key)
		if _, ok := spell[k]; !ok {
			spell[k] = r.Key
		}
		items = append(items, item{k, fold(n), r})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].key != items[j].key {
			return items[i].key < items[j].key
		}
		return items[i].name < items[j].name
	})
	var groups []w9xreg.Group
	for _, it := range items {
		root, key, _ := strings.Cut(spell[it.key], `\`)
		if n := len(groups); n == 0 || groups[n-1].Root != root {
			groups = append(groups, w9xreg.Group{Root: root})
		}
		g := &groups[len(groups)-1]
		g.Entries = append(g.Entries, w9xreg.Entry{Key: key, Value: corkValue(it.r)})
	}
	var b bytes.Buffer
	if err := w9xreg.WriteReg(&b, groups...); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func randText(rnd *rand.Rand, n int) string {
	r := []rune("abcXYZ019 _-.,\\\"'%${}=[]:;éß")
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteRune(r[rnd.Intn(len(r))])
	}
	return b.String()
}

// TestINSTALLREGMatchesWriteReg: Cork's INSTALL.REG and w9xreg.WriteReg
// agree byte for byte (docs/install.md), over random entries: every value
// type, hex lines long enough to wrap, backslashes and quotes in names and
// data, keys differing in case.
func TestINSTALLREGMatchesWriteReg(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	roots := []string{"HKEY_LOCAL_MACHINE", "HKEY_CURRENT_USER", "HKEY_CLASSES_ROOT"}
	for iter := 0; iter < 300; iter++ {
		var regs []manifest.Reg
		seen := map[string]bool{}
		for n := 1 + rnd.Intn(12); n > 0; n-- {
			key := roots[rnd.Intn(len(roots))] + `\Software\` + []string{"Example", "EXAMPLE", "Co", `Co\Game`, `co\game`}[rnd.Intn(5)]
			name := []string{"@", "Path", "path", "Mode", `A"B`, `C\D`, "Long name " + randText(rnd, 5)}[rnd.Intn(7)]
			id := fold(key) + "\x00" + fold(name)
			if seen[id] {
				continue
			}
			seen[id] = true
			r := manifest.Reg{Key: key, Name: name}
			kind := rnd.Intn(5)
			if name == "@" { // the default value is a string (docs/install.md)
				kind = 0
			}
			switch kind {
			case 0:
				r.Type, r.Value = "string", randText(rnd, rnd.Intn(12))
			case 1:
				r.Type, r.Value = "dword", int64(rnd.Uint32())
			case 2:
				b := make([]byte, rnd.Intn(60))
				rnd.Read(b)
				r.Type, r.Value = "binary", hex.EncodeToString(b)
			case 3:
				r.Type, r.Value = "expand_string", `%WINDIR%\`+randText(rnd, rnd.Intn(40))
			default:
				var ss []string
				for i := rnd.Intn(4); i > 0; i-- {
					ss = append(ss, randText(rnd, 1+rnd.Intn(20)))
				}
				r.Type, r.Value = "multi_string", ss
			}
			regs = append(regs, r)
		}
		var got bytes.Buffer
		if err := regedit.Write(&got, regs); err != nil {
			t.Fatalf("iteration %d: %v", iter, err)
		}
		want := viaWriteReg(t, regs)
		if !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("iteration %d differs\ncork:\n%q\nWriteReg:\n%q\nentries: %s", iter, got.String(), want, fmt.Sprint(regs))
		}
		if !bytes.HasPrefix(want, []byte("REGEDIT4\r\n")) || !bytes.HasSuffix(want, []byte("\r\n")) || bytes.HasSuffix(want, []byte("\r\n\r\n")) {
			t.Fatalf("iteration %d: header or ending", iter)
		}
	}
}
