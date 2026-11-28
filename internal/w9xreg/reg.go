package w9xreg

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// ParseReg reads a REGEDIT4 file, as WriteReg writes and REGEDIT /S
// imports: [root\key] sections and "name"=value lines, a value a quoted
// string (\\ and \" escaped), dword:XXXXXXXX, hex:… or hex(N):…, a long
// hex value continued with a trailing backslash. Lines starting with ";"
// are comments. Deletions ([-key], "name"=-) aren't supported: they're
// refused, since what they remove can't be checked as added.
func ParseReg(data []byte) ([]Group, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(strings.TrimPrefix(lines[0], "\xef\xbb\xbf")) != "REGEDIT4" {
		return nil, fmt.Errorf("not a REGEDIT4 file (its first line must be REGEDIT4)")
	}
	var groups []Group
	var cur *Group
	key := ""
	for i := 1; i < len(lines); i++ {
		n := i + 1
		line := strings.TrimSpace(lines[i])
		for strings.HasSuffix(line, `\`) && i+1 < len(lines) { // a hex value continued
			i++
			line = strings.TrimSuffix(line, `\`) + strings.TrimSpace(lines[i])
		}
		switch {
		case line == "" || strings.HasPrefix(line, ";"):
		case strings.HasPrefix(line, "["):
			if !strings.HasSuffix(line, "]") {
				return nil, fmt.Errorf("line %d: unterminated key %s", n, line)
			}
			path := line[1 : len(line)-1]
			if strings.HasPrefix(path, "-") {
				return nil, fmt.Errorf("line %d: deleting a key isn't supported", n)
			}
			root, rest, _ := strings.Cut(path, `\`)
			if cur == nil || !strings.EqualFold(cur.Root, root) {
				groups = append(groups, Group{Root: strings.ToUpper(root)})
				cur = &groups[len(groups)-1]
			}
			key = rest
			cur.Entries = append(cur.Entries, Entry{Key: key})
		default:
			if cur == nil {
				return nil, fmt.Errorf("line %d: a value outside a key", n)
			}
			v, err := parseRegValue(line)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			cur.Entries = append(cur.Entries, Entry{Key: key, Value: v})
		}
	}
	return groups, nil
}

// parseRegValue reads one "name"=value (or @=value) line.
func parseRegValue(line string) (*Value, error) {
	v := &Value{}
	rest := ""
	switch {
	case strings.HasPrefix(line, "@="):
		rest = line[2:]
	case strings.HasPrefix(line, `"`):
		name, after, err := regString(line)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(after, "=") {
			return nil, fmt.Errorf("want \"name\"=value: %s", line)
		}
		v.Name, rest = name, after[1:]
	default:
		return nil, fmt.Errorf("want \"name\"=value: %s", line)
	}
	switch {
	case rest == "-":
		return nil, fmt.Errorf("deleting a value isn't supported")
	case strings.HasPrefix(rest, `"`):
		s, after, err := regString(rest)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(after) != "" {
			return nil, fmt.Errorf("text after the string: %s", after)
		}
		v.Type, v.Data = TypeSZ, append([]byte(s), 0)
	case strings.HasPrefix(rest, "dword:"):
		d, err := strconv.ParseUint(rest[6:], 16, 32)
		if err != nil {
			return nil, fmt.Errorf("bad dword: %s", rest)
		}
		v.Type, v.Data = TypeDWORD, binary.LittleEndian.AppendUint32(nil, uint32(d))
	case strings.HasPrefix(rest, "hex"):
		typ, list, ok := strings.Cut(rest, ":")
		if !ok {
			return nil, fmt.Errorf("bad hex value: %s", rest)
		}
		v.Type = TypeBinary
		if typ != "hex" {
			t, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(typ, "hex("), ")"), 16, 32)
			if err != nil || !strings.HasPrefix(typ, "hex(") {
				return nil, fmt.Errorf("bad hex type: %s", typ)
			}
			v.Type = uint32(t)
		}
		b, err := hex.DecodeString(strings.ReplaceAll(strings.ReplaceAll(list, ",", ""), " ", ""))
		if err != nil {
			return nil, fmt.Errorf("bad hex data: %s", list)
		}
		v.Data = b
	default:
		return nil, fmt.Errorf("unknown value: %s", rest)
	}
	return v, nil
}

// regString reads a quoted string at the start of s, returning it
// unescaped and what follows it.
func regString(s string) (string, string, error) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			if i+1 < len(s) {
				i++
				b.WriteByte(s[i])
			}
		case '"':
			return b.String(), s[i+1:], nil
		default:
			b.WriteByte(c)
		}
	}
	return "", "", fmt.Errorf("unterminated string: %s", s)
}

// Lookup returns the value name of the key at path (backslash-separated,
// below k), names compared case-insensitively, or nil.
func (k *Key) Lookup(path, name string) *Value {
	for _, part := range strings.Split(path, `\`) {
		if part == "" {
			continue
		}
		if k = k.subkey(part); k == nil {
			return nil
		}
	}
	for i := range k.Values {
		if strings.EqualFold(k.Values[i].Name, name) {
			return &k.Values[i]
		}
	}
	return nil
}
