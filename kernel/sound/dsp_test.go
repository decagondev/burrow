package sound

import (
	"encoding/binary"
	"slices"
	"syscall"
	"testing"
)

type mem struct{ b []byte }

func (m *mem) in(va uint64, b []byte) error  { copy(b, m.b); return nil }
func (m *mem) out(va uint64, b []byte) error { m.b = append([]byte(nil), b...); return nil }

func ioctlInt(t *testing.T, h *handle, req uint64, v int) int {
	t.Helper()
	m := &mem{b: binary.LittleEndian.AppendUint32(nil, uint32(int32(v)))}
	if _, err := h.Ioctl(req, 0x1000, m.in, m.out); err != nil {
		t.Fatalf("ioctl %#x: %v", req, err)
	}
	return int(int32(binary.LittleEndian.Uint32(m.b)))
}

func TestConvertToFrames(t *testing.T) {
	out, used := Format{AFMT_U8, 1}.Convert(nil, []byte{0x80, 0xFF, 0x00})
	if used != 3 || !slices.Equal(out, []int16{0, 0, 0x7F00, 0x7F00, -0x8000, -0x8000}) {
		t.Errorf("u8 mono: %d %x", used, out)
	}
	out, used = Format{AFMT_S16_LE, 1}.Convert(nil, []byte{0x34, 0x12, 0xFF})
	if used != 2 || !slices.Equal(out, []int16{0x1234, 0x1234}) {
		t.Errorf("s16 mono with a partial frame: %d %x", used, out)
	}
	out, used = Format{AFMT_S16_LE, 2}.Convert(nil, []byte{1, 2, 3, 4, 5})
	if used != 4 || !slices.Equal(out, []int16{0x0201, 0x0403}) {
		t.Errorf("s16 stereo: %d %x", used, out)
	}
}

// W22-S02: OSS's defaults, its set-up ioctls answering what is in force,
// partial frames carried across writes; W60-S02: any number of openers.
func TestDSPHandle(t *testing.T) {
	c := newCard()
	m := newMix(c)
	d := NewDSP(m, nil)
	dev, err := d.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(); err != nil {
		t.Errorf("second open: %v", err)
	}
	h := dev.(*handle)
	if h.s.rate != 8000 || h.f != (Format{AFMT_U8, 1}) {
		t.Errorf("defaults: %d Hz %+v", h.s.rate, h.f)
	}
	for _, x := range []struct {
		what         string
		req          uint64
		ask, inForce int
	}{
		{"SETFMT", SNDCTL_DSP_SETFMT, AFMT_S16_LE, AFMT_S16_LE},
		{"SETFMT of AFMT_S16_BE, not done", SNDCTL_DSP_SETFMT, 0x20, AFMT_S16_LE},
		{"CHANNELS", SNDCTL_DSP_CHANNELS, 2, 2},
		{"STEREO", SNDCTL_DSP_STEREO, 1, 1},
		{"SPEED", SNDCTL_DSP_SPEED, 96000, 96000},
		{"SPEED beyond reason", SNDCTL_DSP_SPEED, 1 << 20, maxRate},
		{"SPEED", SNDCTL_DSP_SPEED, 48000, 48000},
	} {
		if got := ioctlInt(t, h, x.req, x.ask); got != x.inForce {
			t.Errorf("%s: %d, want %d", x.what, got, x.inForce)
		}
	}
	h.Write([]byte{1, 2, 3})       // three bytes of a four-byte frame
	h.Write([]byte{4, 5, 6, 7, 8}) // completes it and one more
	if !slices.Equal(h.s.r.hist, []int16{0x0201, 0x0403, 0x0605, 0x0807}) {
		t.Errorf("queued %x", h.s.r.hist)
	}
	v := &mem{}
	if _, err := h.Ioctl(SNDCTL_DSP_GETOSPACE, 0x1000, v.in, v.out); err != nil || len(v.b) != 16 {
		t.Fatalf("GETOSPACE: %v %d bytes", err, len(v.b))
	}
	le := binary.LittleEndian
	if le.Uint32(v.b) != 30 || le.Uint32(v.b[4:]) != 31 || le.Uint32(v.b[8:]) != 4096 || le.Uint32(v.b[12:]) != 31*4096-8 {
		t.Errorf("audio_buf_info % x", v.b)
	}
	if got := ioctlInt(t, h, SNDCTL_DSP_GETODELAY, 0); got != 8 {
		t.Errorf("GETODELAY = %d, want 8", got)
	}
	// a buffer asked for is made, but not one shorter than 100 ms
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 2<<16|10)
	if _, frags, frag := h.s.space(); frag != 256 || frags != 19 {
		t.Errorf("two fragments of 1024 bytes became %d of %d frames", frags, frag)
	}
	if _, err := h.Ioctl(0x5099, 0, v.in, v.out); err != syscall.ENOTTY {
		t.Errorf("unknown ioctl: %v", err)
	}
	if rev, _ := h.Poll(); rev != pollOut {
		t.Errorf("Poll = %#x, want POLLOUT", rev)
	}
}
