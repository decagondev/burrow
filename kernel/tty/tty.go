// Package tty is the terminal line discipline (E09.F04): what sits between
// the keyboard/serial bytes and a program's read(0). In canonical mode it
// collects a line (echo, erase, kill, ^D), in raw mode it passes bytes on
// at once; ISIG turns ^C, ^\ and ^Z into signals for the foreground
// process group. Linux's termios layout and defaults, so musl's isatty,
// tcgetattr and cfmakeraw work unchanged. A TTY is the console's terminal
// or the slave of a pseudo-terminal pair (pty.go, W16-S03). Pure: tested on
// the host.
package tty

import (
	"io"
	"sync"
	"syscall"
	"time"
)

// termios flags (Linux asm-generic/termbits.h).
const (
	ICRNL  = 0x100  // iflag: CR -> NL on input
	IUTF8  = 0x4000 // iflag: erase takes a whole UTF-8 character
	OPOST  = 0x1    // oflag
	ONLCR  = 0x4
	CS8    = 0x30 // cflag
	CREAD  = 0x80
	B38400 = 0xF
	ISIG   = 0x1 // lflag
	ICANON = 0x2
	ECHO   = 0x8
	ECHOE  = 0x10
	ECHOK  = 0x20
	ECHONL = 0x40
	TOSTOP = 0x100 // a background job's write raises SIGTTOU (kernel/proc, W35-S01)
	IEXTEN = 0x8000

	VINTR  = 0 // c_cc indices
	VQUIT  = 1
	VERASE = 2
	VKILL  = 3
	VEOF   = 4
	VTIME  = 5
	VMIN   = 6
	VSUSP  = 10
	NCCS   = 19

	SIGHUP   = 1
	SIGINT   = 2
	SIGQUIT  = 3
	SIGTSTP  = 20
	SIGWINCH = 28
)

// Termios is the kernel's struct termios (36 bytes; not glibc's).
type Termios struct {
	Iflag, Oflag, Cflag, Lflag uint32
	Line                       uint8
	CC                         [NCCS]uint8
}

// Default is a fresh terminal: canonical mode with echo and signals.
func Default() Termios {
	t := Termios{Iflag: ICRNL, Oflag: OPOST | ONLCR, Cflag: CS8 | CREAD | B38400,
		Lflag: ISIG | ICANON | ECHO | ECHOE | ECHOK | IEXTEN}
	t.CC[VINTR], t.CC[VQUIT], t.CC[VERASE], t.CC[VKILL] = 0x03, 0x1C, 0x7F, 0x15
	t.CC[VEOF], t.CC[VTIME], t.CC[VMIN], t.CC[VSUSP] = 0x04, 0, 1, 0x1A
	return t
}

// TTY is one terminal. Input comes from Input (driver goroutines), output
// goes to the writer it was made with; reads block until there is input.
type TTY struct {
	mu      sync.Mutex
	out     io.Writer
	termios Termios
	line    []byte // canonical: the line being edited
	ready   []byte // what read may return now
	eof     int    // pending end-of-file marks (^D on an empty line)
	changed chan struct{}
	fg      int // foreground process group
	sid     int // the session it serves, 0 for none (session.go)
	readers int // blocked in ReadCancel
	rows    uint16
	cols    uint16
	opost   bool // a pty slave: output is processed (ONLCR), as Linux's n_tty does
	hung    bool // a pty slave whose master closed: reads see end of file

	// Signal sends sig to process group pgrp (set by the kernel).
	Signal func(pgrp, sig int)
}

// New is the console's terminal. Its line editing knows UTF-8, as Linux's
// console's does; a pseudo-terminal's starts without (NewPair), as there.
func New(out io.Writer, rows, cols int) *TTY {
	tm := Default()
	tm.Iflag |= IUTF8
	return &TTY{out: out, termios: tm, changed: make(chan struct{}), rows: uint16(rows), cols: uint16(cols)}
}

func (t *TTY) notify() { close(t.changed); t.changed = make(chan struct{}) }

func (t *TTY) echo(b ...byte) {
	if t.termios.Lflag&ECHO != 0 {
		t.out.Write(t.cook(b))
	}
}

// Input is one byte typed on the keyboard or received on the serial line.
func (t *TTY) Input(b byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hung {
		return
	}
	tm := &t.termios
	if b == '\r' && tm.Iflag&ICRNL != 0 {
		b = '\n'
	}
	if tm.Lflag&ISIG != 0 {
		sig := 0
		switch b {
		case tm.CC[VINTR]:
			sig = SIGINT
		case tm.CC[VQUIT]:
			sig = SIGQUIT
		case tm.CC[VSUSP]:
			sig = SIGTSTP
		}
		if sig != 0 {
			t.line, t.ready = t.line[:0], t.ready[:0] // flush, as Linux does without NOFLSH
			t.echo('^', b+'@', '\n')
			t.signalFG(sig)
			t.notify()
			return
		}
	}
	if tm.Lflag&ICANON == 0 { // raw: every byte is input at once
		t.ready = append(t.ready, b)
		t.echo(b)
		t.notify()
		return
	}
	switch {
	case b == tm.CC[VERASE] || b == '\b':
		if t.eraseChar() && tm.Lflag&ECHOE != 0 {
			t.echo('\b', ' ', '\b')
		}
	case b == tm.CC[VKILL]:
		for t.eraseChar() {
			t.echo('\b', ' ', '\b')
		}
	case b == tm.CC[VEOF]:
		if len(t.line) == 0 {
			t.eof++
		}
		t.ready = append(t.ready, t.line...)
		t.line = t.line[:0]
		t.notify()
	case b == '\n':
		t.line = append(t.line, '\n')
		t.ready = append(t.ready, t.line...)
		t.line = t.line[:0]
		if tm.Lflag&ECHO != 0 || tm.Lflag&ECHONL != 0 {
			t.out.Write(t.cook([]byte{'\n'}))
		}
		t.notify()
	case b >= 0x20 || b == '\t':
		t.line = append(t.line, b)
		t.echo(b)
	}
}

// eraseChar takes the last character off the line being edited: with IUTF8
// all of its bytes, else one. False: the line is empty.
func (t *TTY) eraseChar() bool {
	n := len(t.line)
	if n == 0 {
		return false
	}
	n--
	for t.termios.Iflag&IUTF8 != 0 && n > 0 && t.line[n]&0xC0 == 0x80 {
		n-- // a continuation byte: its first one goes too
	}
	t.line = t.line[:n]
	return true
}

// ReadCancel blocks until input is ready: a whole line in canonical mode
// (at most len(p) of it), end of file after ^D, or EINTR on cancel. In
// non-canonical mode with VMIN 0 (W13-S06, termios(3)) it does not wait
// with VTIME 0, and waits at most VTIME tenths of a second otherwise,
// returning 0 then; VMIN above 0 waits for at least one byte.
func (t *TTY) ReadCancel(p []byte, cancel <-chan struct{}) (int, error) {
	var expire <-chan time.Time
	t.mu.Lock()
	poll := t.termios.Lflag&ICANON == 0 && t.termios.CC[VMIN] == 0
	if poll && t.termios.CC[VTIME] > 0 {
		timer := time.NewTimer(time.Duration(t.termios.CC[VTIME]) * 100 * time.Millisecond)
		defer timer.Stop()
		expire = timer.C
	}
	t.mu.Unlock()
	for {
		t.mu.Lock()
		if len(t.ready) > 0 {
			n := copy(p, t.ready)
			if t.termios.Lflag&ICANON != 0 { // never past the end of a line
				if i := indexByte(t.ready[:n], '\n'); i >= 0 {
					n = i + 1
				}
			}
			t.ready = t.ready[n:]
			t.mu.Unlock()
			return n, nil
		}
		if t.eof > 0 || t.hung {
			if !t.hung {
				t.eof--
			}
			t.mu.Unlock()
			return 0, nil
		}
		if poll && expire == nil { // VMIN 0, VTIME 0: nothing there, say so
			t.mu.Unlock()
			return 0, nil
		}
		ch := t.changed
		t.readers++
		t.mu.Unlock()
		select {
		case <-ch:
		case <-expire: // VTIME passed with no input
			t.mu.Lock()
			t.readers--
			t.mu.Unlock()
			return 0, nil
		case <-cancel:
			t.mu.Lock()
			t.readers--
			t.mu.Unlock()
			return 0, syscall.EINTR
		}
		t.mu.Lock()
		t.readers--
		t.mu.Unlock()
	}
}

// Poll reports whether a read would return at once (input or end of file)
// and a channel closed at the next change (poll(2)).
func (t *TTY) Poll() (readable bool, changed <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.ready) > 0 || t.eof > 0 || t.hung, t.changed
}

// Waiting counts a poller waiting for input as a reader (+1, then -1),
// so HasReader is true while it waits.
func (t *TTY) Waiting(delta int) { t.mu.Lock(); t.readers += delta; t.mu.Unlock() }

// HasReader: a program is waiting for input right now.
func (t *TTY) HasReader() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.readers > 0 }

// IsSignal: b would raise a signal (ISIG on and b is INTR, QUIT or SUSP).
func (t *TTY) IsSignal(b byte) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	tm := &t.termios
	return tm.Lflag&ISIG != 0 && (b == tm.CC[VINTR] || b == tm.CC[VQUIT] || b == tm.CC[VSUSP])
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// WriteCancel is output. The console never blocks; a pty slave waits while
// its master's buffer is full (pty.go), and fails with EIO after a hang-up.
func (t *TTY) WriteCancel(p []byte, cancel <-chan struct{}) (int, error) {
	t.mu.Lock()
	if t.hung {
		t.mu.Unlock()
		return 0, syscall.EIO
	}
	cooked, out := t.cook(p), t.out
	t.mu.Unlock()
	if w, waits := out.(cancelWriter); waits {
		if n, err := w.WriteCancel(cooked, cancel); n < len(cooked) {
			return 0, err
		}
		return len(p), nil
	}
	out.Write(cooked)
	return len(p), nil
}

type cancelWriter interface {
	WriteCancel(p []byte, cancel <-chan struct{}) (int, error)
}

func (t *TTY) Read(p []byte) (int, error)  { return t.ReadCancel(p, nil) }
func (t *TTY) Write(p []byte) (int, error) { return t.WriteCancel(p, nil) }
