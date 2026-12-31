package sound

import (
	"testing"
	"time"
)

// BUG-0334: ALSA's pcm_oss reckons its room by GETOPTR, what was heard, and
// waits with poll. While poll went by what the mixer had taken, it said
// writable of a buffer ALSA held to be full: Firefox's audio thread went
// round without rest and seldom saw that a stream had ended.
func TestBUG0334PollGoesByThePointer(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 8<<16|11) // 8 of 512 frames
	const ring, frag = 4096, 512
	h.optr()
	h.WriteNow(make([]byte, ring*4))
	m.fill(time.Now())
	if h.s.r.queued() > ring-frag {
		t.Fatal("the mixer took nothing")
	}
	rev, wait := h.Poll()
	if rev != 0 {
		t.Errorf("Poll = %#x while nothing was heard, want 0", rev)
	}
	c.play(frag / 2)
	select {
	case <-wait:
	default:
		t.Error("the card went on and the waiter was not woken")
	}
	if rev, _ := h.Poll(); rev != 0 {
		t.Errorf("Poll = %#x with half a fragment heard, want 0", rev)
	}
	c.play(frag)
	if rev, _ := h.Poll(); rev != pollOut {
		t.Errorf("Poll = %#x with a fragment heard, want POLLOUT", rev)
	}
}
