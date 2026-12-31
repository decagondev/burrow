// dspread.go is the reading side of an open /dev/dsp (W60-S04): it listens
// to the card's microphone from the first read or trigger on, and gives
// what was heard in the program's format. Never touches a card.
// Docs: docs/man/man4/dsp.4.
package sound

import "syscall"

// listening is the handle's ear, made at its first use and again when the
// program changed its rate.
func (h *handle) listening() (*ear, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rate := h.s.speed()
	switch {
	case h.mic == nil || h.closed:
		return nil, syscall.EINVAL // a card that only plays
	case h.ear != nil && h.ear.rate == rate:
		return h.ear, nil
	case h.ear != nil:
		h.ear.close()
		h.ear = nil
	}
	_, frags, frag := h.s.space()
	e, err := h.mic.listen(rate, frags*frag, h.s.poke)
	if err != nil {
		return nil, err
	}
	h.ear = e
	return e, nil
}

// stopListening forgets what was heard; the next read starts again, unless
// the handle is closed.
func (h *handle) stopListening(forGood bool) {
	h.mu.Lock()
	e := h.ear
	h.ear, h.closed = nil, h.closed || forGood
	h.mu.Unlock()
	if e != nil {
		e.close()
	}
}

// ReadCancel fills p, waiting for that many frames until called away.
func (h *handle) ReadCancel(p []byte, away <-chan struct{}) (int, error) {
	return h.read(p, false, away)
}

// ReadNow is a read with O_NONBLOCK: what is there, or EAGAIN.
func (h *handle) ReadNow(p []byte) (int, error) { return h.read(p, true, nil) }

// read gives whole frames; of one that p has only room for a part of, the
// rest is kept for the next read.
func (h *handle) read(p []byte, now bool, away <-chan struct{}) (int, error) {
	h.rmu.Lock()
	defer h.rmu.Unlock()
	e, err := h.listening()
	if err != nil {
		return 0, err
	}
	n := copy(p, h.left)
	h.left = h.left[n:]
	f := h.format()
	want := (len(p) - n + f.FrameBytes() - 1) / f.FrameBytes()
	frames, err := e.read(want, now, away)
	b := f.Put(nil, frames)
	k := copy(p[n:], b)
	h.left = append(h.left[:len(h.left):len(h.left)], b[k:]...)
	switch n += k; {
	case n > 0 || len(p) == 0:
		return n, nil
	case now:
		return 0, syscall.EAGAIN
	}
	return 0, err
}
