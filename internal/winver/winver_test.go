package winver

import (
	"errors"
	"github.com/DemiCloud/doszer/internal/winver/winvertest"
	"testing"
)

func TestVersion(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
		err  error
	}{
		{"windows 98 se kernel32", winvertest.PE(winvertest.Blob(4<<16|10, 2222)), "4.10.2222", nil},
		{"windows 95 kernel32", winvertest.PE(winvertest.Blob(4<<16, 950)), "4.0.950", nil},
		{"windows 3.1 krnl386", winvertest.NE(winvertest.Blob(3<<16|10, 103)), "3.10.103", nil},
		{"four fields", winvertest.NE(winvertest.Blob(3<<16|11, 1<<16|7)), "3.11.1.7", nil},
		{"pe without resources", winvertest.PE(nil)[:0x200], "", nil},
		{"ne without a table", func() []byte { d := winvertest.NE(nil); d[0x40+0x24] = 0x50; return d }(), "", ErrNone},
	}
	for _, tt := range tests {
		got, err := Version(tt.data)
		switch {
		case tt.want == "" && err == nil:
			t.Errorf("%s: want an error", tt.name)
		case tt.err != nil && !errors.Is(err, tt.err):
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.err)
		case tt.want != "" && (err != nil || got != tt.want):
			t.Errorf("%s: got %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}
}

func TestVersionHostile(t *testing.T) {
	good := winvertest.PE(winvertest.Blob(4<<16|10, 2222))
	for n := 0; n < len(good); n += 7 {
		Version(good[:n]) // must not panic
	}
	g := winvertest.NE(winvertest.Blob(3<<16|10, 103))
	for n := 0; n < len(g); n += 5 {
		Version(g[:n])
	}
	for _, d := range [][]byte{nil, []byte("MZ"), make([]byte, 0x80)} {
		if _, err := Version(d); err == nil {
			t.Errorf("%d bytes: want an error", len(d))
		}
	}
}
