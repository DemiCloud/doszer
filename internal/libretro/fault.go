package libretro

import (
	"fmt"
	"strings"
	"unsafe"
)

// A native fault in the core (an access violation on its emulation
// thread) is invisible to Go's own handler, which only takes faults in
// Go threads, so Windows ends the process without a word. On Windows
// armFault (fault_windows.go) adds a vectored exception handler that
// writes crash.txt as the process dies. This file reads the exception
// the handler is given (EXCEPTION_POINTERS, 64-bit layout) into text.

// faultCodes are the exceptions that end a process, by NTSTATUS.
var faultCodes = map[uint32]string{
	0xC0000005: "EXCEPTION_ACCESS_VIOLATION",
	0xC000001D: "EXCEPTION_ILLEGAL_INSTRUCTION",
	0xC0000094: "EXCEPTION_INT_DIVIDE_BY_ZERO",
	0xC0000096: "EXCEPTION_PRIV_INSTRUCTION",
	0xC00000FD: "EXCEPTION_STACK_OVERFLOW",
	0xC0000409: "STATUS_STACK_BUFFER_OVERRUN",
	0xC0000374: "STATUS_HEAP_CORRUPTION",
	0xC000008C: "EXCEPTION_ARRAY_BOUNDS_EXCEEDED",
	0xC0000025: "EXCEPTION_NONCONTINUABLE_EXCEPTION",
	0xC0000026: "STATUS_INVALID_DISPOSITION",
}

// CONTEXT (x64): the offsets of the registers shown.
var contextRegs = []struct {
	name string
	off  uintptr
}{
	{"rax", 0x78}, {"rcx", 0x80}, {"rdx", 0x88}, {"rbx", 0x90},
	{"rsp", 0x98}, {"rbp", 0xA0}, {"rsi", 0xA8}, {"rdi", 0xB0},
	{"r8", 0xB8}, {"r9", 0xC0}, {"r10", 0xC8}, {"r11", 0xD0},
	{"r12", 0xD8}, {"r13", 0xE0}, {"r14", 0xE8}, {"r15", 0xF0},
	{"rip", 0xF8},
}

// faultOf reads ep (an EXCEPTION_POINTERS) of a fatal exception: its
// code and the report; ok is false for any other exception. module
// names the module an address is in, as "name+0xoffset" ("" unknown);
// memory describes the address's memory, as lines ("" unknown).
func faultOf(ep unsafe.Pointer, module, memory func(addr uintptr) string, tail []string) (code uint32, report string, ok bool) {
	if ep == nil {
		return 0, "", false
	}
	rec := *(*unsafe.Pointer)(ep)
	ctx := unsafe.Add(ep, unsafe.Sizeof(uintptr(0)))
	ctx = *(*unsafe.Pointer)(ctx)
	if rec == nil {
		return 0, "", false
	}
	// EXCEPTION_RECORD: Code uint32, Flags uint32, Record *, Address *,
	// NumberParameters uint32, (pad), Information [15]uintptr.
	code = *(*uint32)(rec)
	name, fatal := faultCodes[code]
	if !fatal {
		return code, "", false
	}
	addr := *(*uintptr)(unsafe.Add(rec, 16))
	n := *(*uint32)(unsafe.Add(rec, 24))
	var info [15]uintptr
	for i := 0; i < int(n) && i < len(info); i++ {
		info[i] = *(*uintptr)(unsafe.Add(rec, 32+uintptr(i)*8))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "native exception 0x%08X %s\n", code, name)
	where := fmt.Sprintf("0x%X", addr)
	if module != nil {
		if m := module(addr); m != "" {
			where += " (" + m + ")"
		}
	}
	fmt.Fprintf(&b, "at: %s\n", where)
	if memory != nil {
		b.WriteString(memory(addr)) // the region and the bytes at the address
	}
	if code == 0xC0000005 && n >= 2 {
		kind := map[uintptr]string{0: "reading", 1: "writing", 8: "executing"}[info[0]]
		if kind == "" {
			kind = fmt.Sprintf("access %d", info[0])
		}
		fmt.Fprintf(&b, "%s address 0x%X\n", kind, info[1])
	}
	if ctx != nil {
		b.WriteString("registers:\n")
		for i, r := range contextRegs {
			fmt.Fprintf(&b, "  %-3s %016X", r.name, *(*uint64)(unsafe.Add(ctx, r.off)))
			if i%4 == 3 || i == len(contextRegs)-1 {
				b.WriteByte('\n')
			}
		}
	}
	fmt.Fprintf(&b, "\nlast %d core log lines:\n", len(tail))
	for _, l := range tail {
		b.WriteString(l + "\n")
	}
	return code, b.String(), true
}

// watchTailTry is the core log's last lines, or none if the log is
// locked (the fault may have come with its lock held).
func watchTailTry() []string {
	if !coreWatch.mu.TryLock() {
		return nil
	}
	defer coreWatch.mu.Unlock()
	return append([]string(nil), coreWatch.tail...)
}
