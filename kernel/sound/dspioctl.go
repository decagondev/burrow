// dspioctl.go answers OSS's requests on an open /dev/dsp (W22-S02): the
// rate, format and channels, how much room there is, how much is still to
// be heard, and the pointer ALSA's pcm_oss asks for (BUG-0244). Sizes are
// in the program's bytes. Never touches a card.
// Docs: docs/man/man4/dsp.4, <linux/soundcard.h>.
package sound

import (
	"encoding/binary"
	"syscall"
)

// OSS ioctl requests (<linux/soundcard.h>), checked on Burrow by user/tone.c,
// which is built against that header.
const (
	SNDCTL_DSP_RESET       = 0x00005000
	SNDCTL_DSP_SYNC        = 0x00005001
	SNDCTL_DSP_SPEED       = 0xC0045002
	SNDCTL_DSP_STEREO      = 0xC0045003
	SNDCTL_DSP_GETBLKSIZE  = 0xC0045004
	SNDCTL_DSP_SETFMT      = 0xC0045005
	SNDCTL_DSP_CHANNELS    = 0xC0045006
	SNDCTL_DSP_POST        = 0x00005008
	SNDCTL_DSP_SETFRAGMENT = 0xC004500A
	SNDCTL_DSP_GETFMTS     = 0x8004500B
	SNDCTL_DSP_GETOSPACE   = 0x8010500C
	SNDCTL_DSP_GETCAPS     = 0x8004500F
	SNDCTL_DSP_GETOPTR     = 0x800C5012 // struct count_info: bytes, blocks, ptr (BUG-0244)
	SNDCTL_DSP_GETODELAY   = 0x80045017
)

// Ioctl answers OSS's playback requests.
func (h *handle) Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	put := func(vs ...int) (int64, error) {
		b := make([]byte, 0, 4*len(vs))
		for _, v := range vs {
			b = binary.LittleEndian.AppendUint32(b, uint32(int32(v)))
		}
		return 0, out(arg, b)
	}
	switch req {
	case SNDCTL_DSP_RESET:
		h.wmu.Lock()
		defer h.wmu.Unlock()
		h.mu.Lock()
		defer h.mu.Unlock()
		h.s.reset()
		h.partial, h.blocks = h.partial[:0], 0
		return 0, nil
	case SNDCTL_DSP_SYNC:
		return 0, h.s.drain(nil)
	case SNDCTL_DSP_POST:
		return 0, nil
	case SNDCTL_DSP_SPEED, SNDCTL_DSP_SETFMT, SNDCTL_DSP_CHANNELS, SNDCTL_DSP_STEREO, SNDCTL_DSP_SETFRAGMENT:
		b := make([]byte, 4)
		if err := in(arg, b); err != nil {
			return 0, err
		}
		return put(h.set(req, int(int32(binary.LittleEndian.Uint32(b)))))
	case SNDCTL_DSP_GETFMTS:
		return put(AFMT_U8 | AFMT_S16_LE)
	case SNDCTL_DSP_GETCAPS:
		return put(0) // no duplex, no trigger, no mmap
	case SNDCTL_DSP_GETOPTR:
		return put(h.optr())
	}
	fb := h.format().FrameBytes()
	free, frags, frag := h.s.space()
	switch req {
	case SNDCTL_DSP_GETBLKSIZE:
		return put(frag * fb)
	case SNDCTL_DSP_GETOSPACE: // audio_buf_info: fragments, fragstotal, fragsize, bytes
		return put(free/frag, frags, frag*fb, free*fb)
	case SNDCTL_DSP_GETODELAY:
		_, left := h.s.played()
		return put(left * fb)
	}
	return 0, syscall.ENOTTY
}

// set takes a setting and returns the one in force. The buffer asked for is
// in bytes, and usually asked for first: it is worked out again each time.
func (h *handle) set(req uint64, v int) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	got := v
	switch req {
	case SNDCTL_DSP_SPEED:
		got = h.s.setRate(v)
	case SNDCTL_DSP_SETFMT:
		if v == AFMT_U8 || v == AFMT_S16_LE {
			h.f.Fmt = v
		}
		got = h.f.Fmt // the nearest OSS can do
	case SNDCTL_DSP_CHANNELS:
		if v == 1 || v == 2 {
			h.f.Channels = v
		}
		got = h.f.Channels
	case SNDCTL_DSP_STEREO: // 0 mono, 1 stereo
		if v == 0 || v == 1 {
			h.f.Channels = v + 1
		}
		got = h.f.Channels - 1
	case SNDCTL_DSP_SETFRAGMENT:
		h.setFragment(v)
	}
	if h.frag > 0 {
		h.s.setFragments(h.frag/h.f.FrameBytes(), h.ring/h.frag)
	}
	return got
}

// setFragment keeps SETFRAGMENT's request: 2^(low 16 bits) bytes a
// fragment, at most the high 16 bits of them (0x7FFF: as many as usual).
func (h *handle) setFragment(v int) {
	shift, n := min(max(v&0xFFFF, 4), 16), v>>16&0xFFFF
	h.frag = 1 << shift
	if n == 0 || n == 0x7FFF {
		n = max(2, defaultFrag*defaultFrags*h.f.FrameBytes()/h.frag)
	}
	h.ring = n * h.frag
}

// optr is GETOPTR's count_info, in the program's bytes: all heard since
// the open or RESET, the fragments heard since the last call, and where
// that is in the buffer, wrapped as pcm_oss wraps its own (BUG-0244).
func (h *handle) optr() (bytes, blocks, ptr int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fb := h.f.FrameBytes()
	frag, ring := h.frag, h.ring
	if frag == 0 {
		frag, ring = defaultFrag*fb, defaultFrag*defaultFrags*fb
	}
	heard, _ := h.s.played()
	n := heard * fb / frag
	blocks, h.blocks = n-h.blocks, n
	return heard * fb, blocks, heard * fb % ring
}
