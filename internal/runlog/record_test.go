package runlog

import "testing"

// Text printed through Stdout and Stderr can't drive the terminal: a ZIP
// comment once set the window title and cleared the screen.
func TestEscape(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain text\n", "plain text\n"},
		{"tab\tCRLF\r\n", "tab\tCRLF\r\n"},
		{"Café ✓", "Café ✓"},
		{"\x1b]0;pwned\x07", `\x1b]0;pwned\x07`},
		{"a\x1b[2Jb", `a\x1b[2Jb`},
		{"del\x7f", `del\x7f`},
		{"csi\u009b2J", `csi\u009b2J`},
		{"bad \xff utf-8", "bad \xff utf-8"},
	}
	for _, tt := range tests {
		if got := string(Escape([]byte(tt.in))); got != tt.want {
			t.Errorf("Escape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
