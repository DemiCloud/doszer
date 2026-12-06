//go:build windows && amd64

package libretro

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/DemiCloud/doszer/internal/runlog"
	"github.com/ebitengine/purego"
)

var faultOnce sync.Once

// armFault adds a vectored exception handler, last in line (Go's own
// runs first, for its threads). On a fatal exception it writes
// crash.txt - the code, the address and its module, the registers, the
// core log's tail - and ends the run as crashed, then lets the
// exception go on: it changes nothing about how the process dies. No
// save state is taken: the core is in an unknown state. Not tested
// against a real fault, which cannot be made on demand.
func armFault() {
	faultOnce.Do(func() {
		k32 := syscall.NewLazyDLL("kernel32.dll")
		add := k32.NewProc("AddVectoredExceptionHandler")
		getModule := k32.NewProc("GetModuleHandleExW")
		getName := k32.NewProc("GetModuleFileNameW")
		module := func(addr uintptr) string {
			var h uintptr
			// FROM_ADDRESS | UNCHANGED_REFCOUNT
			if r, _, _ := getModule.Call(0x4|0x2, addr, uintptr(unsafe.Pointer(&h))); r == 0 {
				return ""
			}
			buf := make([]uint16, 520)
			n, _, _ := getName.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			if n == 0 {
				return fmt.Sprintf("module at 0x%X", h)
			}
			return fmt.Sprintf("%s+0x%X", filepath.Base(string(utf16.Decode(buf[:n]))), addr-h)
		}
		query := k32.NewProc("VirtualQuery")
		// memory describes addr's region (VirtualQuery) and, if it can be
		// read, the 64 bytes at it.
		memory := func(addr uintptr) string {
			var mbi struct { // MEMORY_BASIC_INFORMATION, 64-bit
				Base, AllocBase    uintptr
				AllocProtect, _    uint32
				Size               uintptr
				State, Protect, Ty uint32
				_                  uint32
			}
			if r, _, _ := query.Call(addr, uintptr(unsafe.Pointer(&mbi)), unsafe.Sizeof(mbi)); r == 0 {
				return "region: unknown (VirtualQuery failed)\n"
			}
			var b strings.Builder
			fmt.Fprintf(&b, "region: base 0x%X allocation base 0x%X size 0x%X state 0x%X protect 0x%X type 0x%X\n",
				mbi.Base, mbi.AllocBase, mbi.Size, mbi.State, mbi.Protect, mbi.Ty)
			const commit = 0x1000
			const noRead = 0x1 | 0x100 // PAGE_NOACCESS, PAGE_GUARD
			if mbi.State == commit && mbi.Protect&noRead == 0 && mbi.Base+mbi.Size >= addr+64 {
				fmt.Fprintf(&b, "bytes at address: % X\n", unsafe.Slice(*(**byte)(unsafe.Pointer(&addr)), 64))
			}
			return b.String()
		}
		cb := purego.NewCallback(func(ep uintptr) uintptr {
			code, report, ok := faultOf(*(*unsafe.Pointer)(unsafe.Pointer(&ep)), module, memory, watchTailTry())
			if ok {
				runlog.Fatal("crash.txt", fmt.Sprintf("native exception 0x%08X", code), report)
			}
			return 0 // EXCEPTION_CONTINUE_SEARCH
		})
		add.Call(0, cb)
	})
}
