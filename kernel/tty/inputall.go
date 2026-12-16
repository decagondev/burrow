package tty

// inputall.go - a key's bytes given to the terminal together (BUG-0220).
// A key such as Down types three bytes, ESC [ B. Linux's console queues a
// key's whole sequence before it wakes a reader, and programs rely on it:
// btop reads whatever is waiting when it wakes and takes a lone ESC as the
// Escape key. Input wakes the reader after every byte, so InputAll queues
// bytes that arrived together at once in raw mode, and EscapeTail tells
// the console's feeder which trailing bytes still wait for the rest of
// their sequence. It never holds a byte itself: the caller decides how
// long a tail may wait (one tick, then it goes as it is: a lone ESC is the
// Escape key). Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0220).

// InputAll is p typed at once. In canonical mode, or when p holds a byte
// that raises a signal, it is Input byte by byte; in raw mode a reader
// sees all of p in one read.
func (t *TTY) InputAll(p []byte) {
	t.mu.Lock()
	tm := &t.termios
	batch := tm.Lflag&ICANON == 0
	for _, b := range p {
		if tm.Lflag&ISIG != 0 && (b == tm.CC[VINTR] || b == tm.CC[VQUIT] || b == tm.CC[VSUSP]) {
			batch = false
		}
	}
	if !batch {
		t.mu.Unlock()
		for _, b := range p {
			t.Input(b)
		}
		return
	}
	defer t.mu.Unlock()
	if t.hung || len(p) == 0 {
		return
	}
	start := len(t.ready)
	for _, b := range p {
		if b == '\r' && tm.Iflag&ICRNL != 0 {
			b = '\n'
		}
		t.ready = append(t.ready, b)
	}
	t.echo(t.ready[start:]...)
	t.notify()
}

// EscapeTail is how many bytes at p's end are an escape sequence not yet
// complete: ESC alone, ESC [ or ESC O with parameters and no final byte
// yet, or the console's ESC [ [ before its F-key letter.
func EscapeTail(p []byte) int {
	i := len(p) - 1
	for i >= 0 && p[i] != 0x1b {
		i--
	}
	if i < 0 {
		return 0
	}
	seq := p[i:]
	switch {
	case len(seq) == 1:
		return 1
	case seq[1] == 'O':
		if len(seq) == 2 {
			return 2
		}
		return 0
	case seq[1] != '[':
		return 0 // ESC and a key: Alt+key, complete
	}
	body := seq[2:]
	if len(body) >= 1 && body[0] == '[' { // Linux's F1-F5: ESC [ [ A..E
		if len(body) == 1 {
			return len(seq)
		}
		return 0
	}
	for _, b := range body {
		if b >= 0x40 && b <= 0x7e {
			return 0 // a final byte: complete
		}
	}
	return len(seq)
}
