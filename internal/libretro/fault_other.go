//go:build !(windows && amd64)

package libretro

// armFault does nothing here: the handler is Windows-only.
func armFault() {}
