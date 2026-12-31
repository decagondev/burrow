// bug0244_test.go - BUG-0244: /dev/dsp had no SNDCTL_DSP_GETOPTR, which
// ALSA's pcm_oss asks for its playback pointer, so aplay and sox's play in
// an Alpine container printed "*** OSS: oss_pointer error" and spun for
// ever. GETOPTR gives the bytes played, the fragments played since the
// last call, and the pointer wrapped at the buffer SETFRAGMENT asked for.
package sound

import (
	"encoding/binary"
	"testing"
	"time"
)

// getOPtr is struct count_info: bytes, blocks, ptr.
func getOPtr(t *testing.T, h *handle) (bytes, blocks, ptr int) {
	t.Helper()
	m := &mem{b: make([]byte, 12)}
	if _, err := h.Ioctl(SNDCTL_DSP_GETOPTR, 0x1000, m.in, m.out); err != nil {
		t.Fatalf("GETOPTR: %v", err)
	}
	v := func(i int) int { return int(int32(binary.LittleEndian.Uint32(m.b[4*i:]))) }
	return v(0), v(1), v(2)
}

func TestBug0244GetOPtr(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 4<<16|12) // four fragments of 4096 bytes
	if b, k, p := getOPtr(t, h); b != 0 || k != 0 || p != 0 {
		t.Fatalf("before a write: bytes %d blocks %d ptr %d", b, k, p)
	}
	// play has all but left bytes of what was written heard
	play := func(left int) {
		h.s.draining = true
		for {
			m.fill(time.Now())
			_, frames := h.s.played()
			if 4*frames <= left {
				return
			}
			c.play(min(frames-left/4, fakePeriod))
		}
	}
	h.Write(make([]byte, 19200))
	play(1200)
	if b, k, p := getOPtr(t, h); b != 18000 || k != 4 || p != 18000%16384 {
		t.Fatalf("18000 played: bytes %d blocks %d ptr %d, want 18000 4 %d", b, k, p, 18000%16384)
	}
	play(0)
	if b, k, p := getOPtr(t, h); b != 19200 || k != 0 || p != 19200%16384 {
		t.Fatalf("all played: bytes %d blocks %d ptr %d", b, k, p)
	}
	ioctlInt(t, h, SNDCTL_DSP_RESET, 0)
	if b, _, p := getOPtr(t, h); b != 0 || p != 0 {
		t.Fatalf("after RESET: bytes %d ptr %d", b, p)
	}
	ioctlInt(t, h, SNDCTL_DSP_CHANNELS, 1) // the program's bytes: half the card's
	h.Write(make([]byte, 6000))
	play(0)
	if b, _, p := getOPtr(t, h); b != 6000 || p != 6000%16384 {
		t.Fatalf("mono: bytes %d ptr %d, want 6000", b, p)
	}
}
