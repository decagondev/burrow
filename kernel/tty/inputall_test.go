package tty

import (
	"testing"
	"time"
)

// TestBUG0220KeySequenceInOneRead: a raw reader already waiting gets a
// key's whole escape sequence in one read, never a lone ESC.
func TestBUG0220KeySequenceInOneRead(t *testing.T) {
	tt := New(&buf{}, 25, 80)
	raw := tt.Termios()
	raw.Lflag &^= ICANON | ECHO | ISIG
	raw.Iflag &^= ICRNL
	tt.SetTermios(raw, false)
	for i := 0; i < 200; i++ {
		got := make(chan string)
		go func() {
			p := make([]byte, 64)
			n, _ := tt.Read(p)
			got <- string(p[:n])
		}()
		for !tt.HasReader() {
			time.Sleep(10 * time.Microsecond)
		}
		tt.InputAll([]byte("\x1b[B"))
		if s := <-got; s != "\x1b[B" {
			t.Fatalf("read %d: %q, want the whole sequence", i, s)
		}
	}
}

// TestInputAllCanonicalAndSignals: in canonical mode, and with a signal
// key among the bytes, InputAll is Input byte by byte.
func TestInputAllCanonicalAndSignals(t *testing.T) {
	out := &buf{}
	tt := New(out, 25, 80)
	tt.InputAll([]byte("ab\x7fc\r"))
	if got := read(t, tt, 64); got != "ac\n" {
		t.Errorf("canonical: %q", got)
	}
	raw := tt.Termios()
	raw.Lflag &^= ICANON | ECHO
	tt.SetTermios(raw, false)
	tt.InputAll([]byte("x\x03y")) // ISIG still on: ^C flushes and signals
	if got := read(t, tt, 64); got != "y" {
		t.Errorf("after ^C: %q", got)
	}
}

func TestEscapeTail(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int
	}{
		{"", 0}, {"abc", 0}, {"\x1b", 1}, {"a\x1b", 1}, {"\x1b[", 2}, {"\x1b[1;5", 5},
		{"\x1b[B", 0}, {"x\x1b[1;5C", 0}, {"\x1bO", 2}, {"\x1bOP", 0}, {"\x1bx", 0},
		{"\x1b[[", 3}, {"\x1b[[A", 0}, {"\x1b[<0;10;5", 9}, {"\x1b[<0;10;5M", 0},
		{"\x1b[A\x1b", 1}, {"\x1b[6~", 0},
	} {
		if got := EscapeTail([]byte(c.in)); got != c.want {
			t.Errorf("EscapeTail(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}
