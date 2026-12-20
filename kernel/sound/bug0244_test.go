// bug0244_test.go - BUG-0244: /dev/dsp had no SNDCTL_DSP_GETOPTR, which
// ALSA's pcm_oss asks for its playback pointer, so aplay and sox's play in
// an Alpine container printed "*** OSS: oss_pointer error" and spun for
// ever. GETOPTR gives the bytes played, the fragments played since the
// last call, and the pointer wrapped at the buffer SETFRAGMENT asked for.
package sound

import (
	"encoding/binary"
	"testing"
)

// delayOut is fakeOut with the bytes still queued set by the test.
type delayOut struct {
	fakeOut
	delay int
}

func (o *delayOut) Delay() int { return o.delay }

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
	out := &delayOut{fakeOut: fakeOut{changed: make(chan struct{})}}
	dev, err := NewDSP(out).Open()
	if err != nil {
		t.Fatal(err)
	}
	h := dev.(*handle)
	defer h.Close()
	ioctlInt(t, h, SNDCTL_DSP_SETFMT, AFMT_S16_LE)
	ioctlInt(t, h, SNDCTL_DSP_CHANNELS, 2)
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 4<<16|12) // four fragments of 4096 bytes
	if b, k, p := getOPtr(t, h); b != 0 || k != 0 || p != 0 {
		t.Fatalf("before a write: bytes %d blocks %d ptr %d", b, k, p)
	}
	h.Write(make([]byte, 20000))
	out.delay = 1000
	if b, k, p := getOPtr(t, h); b != 19000 || k != 4 || p != 19000%16384 {
		t.Fatalf("19000 played: bytes %d blocks %d ptr %d, want 19000 4 %d", b, k, p, 19000%16384)
	}
	out.delay = 0
	if b, k, p := getOPtr(t, h); b != 20000 || k != 0 || p != 20000%16384 {
		t.Fatalf("all played: bytes %d blocks %d ptr %d", b, k, p)
	}
	ioctlInt(t, h, SNDCTL_DSP_RESET, 0)
	if b, _, p := getOPtr(t, h); b != 0 || p != 0 {
		t.Fatalf("after RESET: bytes %d ptr %d", b, p)
	}
	ioctlInt(t, h, SNDCTL_DSP_CHANNELS, 1) // the program's bytes: half the card's
	h.Write(make([]byte, 6000))
	if b, _, p := getOPtr(t, h); b != 6000 || p != 6000%16384 {
		t.Fatalf("mono: bytes %d ptr %d, want 6000", b, p)
	}
}
