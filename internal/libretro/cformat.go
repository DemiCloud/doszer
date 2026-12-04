package libretro

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"unsafe"
)

// cFormat expands a C printf format from the argument words a variadic
// callback received. Integers and strings are read from the words;
// doubles only on Windows, where a variadic call also copies them into
// the integer slots (elsewhere they are in registers a callback can't
// see, and print as "?"). A word the call didn't pass is garbage, so
// only as many are read as the format asks for.
func cFormat(format string, args []uintptr) string {
	var b strings.Builder
	next := func() (uintptr, bool) {
		if len(args) == 0 {
			return 0, false
		}
		a := args[0]
		args = args[1:]
		return a, true
	}
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		j := i + 1
		for j < len(format) && strings.IndexByte("-+ #0123456789.*", format[j]) >= 0 {
			j++
		}
		long := 0
		for j < len(format) && strings.IndexByte("hlqjzt", format[j]) >= 0 {
			if format[j] == 'l' || format[j] == 'q' || format[j] == 'j' || format[j] == 'z' || format[j] == 't' {
				long++
			}
			j++
		}
		if j >= len(format) {
			b.WriteString(format[i:])
			break
		}
		verb := format[j]
		spec := strings.ReplaceAll(format[i:j], "*", "")
		spec = strings.TrimRight(spec, "hlqjzt")
		if verb == '%' {
			b.WriteByte('%')
			i = j
			continue
		}
		a, ok := next()
		switch {
		case !ok:
			b.WriteString("?")
		case verb == 'd' || verb == 'i':
			if long == 0 {
				fmt.Fprintf(&b, spec+"d", int32(a))
			} else {
				fmt.Fprintf(&b, spec+"d", int64(a))
			}
		case verb == 'u' || verb == 'x' || verb == 'X' || verb == 'o':
			v := uint64(a)
			if long == 0 {
				v = uint64(uint32(a))
			}
			if verb == 'u' {
				verb = 'd'
			}
			fmt.Fprintf(&b, spec+string(verb), v)
		case verb == 'c':
			b.WriteByte(byte(a))
		case verb == 's':
			if a == 0 {
				b.WriteString("(null)")
			} else {
				fmt.Fprintf(&b, spec+"s", goString(*(**byte)(unsafe.Pointer(&a))))
			}
		case verb == 'p':
			fmt.Fprintf(&b, "%#x", uint64(a))
		case strings.IndexByte("fFeEgGaA", verb) >= 0:
			if runtime.GOOS == "windows" {
				fmt.Fprintf(&b, spec+string(verb), math.Float64frombits(uint64(a)))
			} else {
				b.WriteString("?")
			}
		default:
			b.WriteString(format[i : j+1])
		}
		i = j
	}
	return b.String()
}
