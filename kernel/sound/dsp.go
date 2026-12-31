// dsp.go - /dev/dsp (W22-S02): the subset of OSS that small programs,
// SDL's dsp driver and ALSA's pcm_oss (W52-S05, GETOPTR) use. Every open is
// a stream of its own in the card's mixer (W60-S02, mix.go). A write waits
// while the program's buffer is full, until the program is called away;
// O_NONBLOCK takes what fits. Close plays out what was written. The
// requests are in dspioctl.go. Never touches a card itself: everything
// goes through the mixer. Docs: ADR-0022.
package sound

import (
	"io"
	"sync"
	"syscall"

	"burrow/kernel/fs/devfs"
)

const (
	pollOut     = 0x4
	defaultRate = 8000 // OSS's: 8 kHz, unsigned 8-bit, mono
)

// Output is a card's playback, in its frames (16-bit stereo).
type Output interface {
	SetRate(hz int) int               // the rate the card took
	Write(frames []byte) (int, error) // blocks while the ring is full
	Space() (free, total, size int)   // free and total buffers, bytes in one
	Delay() int                       // bytes written and not yet played
	Drain()                           // returns when everything written has played
	Reset()                           // drops what is queued
	Changed() <-chan struct{}         // closed when space frees up
}

// DSP is the /dev/dsp device.
type DSP struct{ mix *Mix }

func NewDSP(mix *Mix) *DSP { return &DSP{mix: mix} }

// Open gives each opener a stream of its own (devfs.Opener).
func (d *DSP) Open() (devfs.Device, error) {
	return &handle{s: d.mix.open(), f: Format{AFMT_U8, 1}}, nil
}

func (d *DSP) Read([]byte) (int, error)  { return 0, io.EOF }
func (d *DSP) Write([]byte) (int, error) { return 0, syscall.EINVAL }

type handle struct {
	s    *stream
	once sync.Once

	wmu     sync.Mutex // one writer at a time
	partial []byte     // the start of a frame the last write ended in
	buf     []int16

	mu     sync.Mutex // the settings
	f      Format
	frag   int // SETFRAGMENT's fragment and buffer, program bytes (0: the mixer's)
	ring   int
	blocks int // fragments played at the last GETOPTR
}

func (h *handle) format() Format { h.mu.Lock(); defer h.mu.Unlock(); return h.f }

func (h *handle) Read(p []byte) (int, error)                           { return h.ReadCancel(p, nil) }
func (h *handle) ReadCancel([]byte, <-chan struct{}) (int, error)      { return 0, syscall.EINVAL } // no recording
func (h *handle) Write(p []byte) (int, error)                          { return h.write(p, false, nil) }
func (h *handle) WriteNow(p []byte) (int, error)                       { return h.write(p, true, nil) }
func (h *handle) WriteCancel(p []byte, c <-chan struct{}) (int, error) { return h.write(p, false, c) }

// write queues p as frames. A start of a frame at its end is kept for the
// next write, and counts as taken.
func (h *handle) write(p []byte, now bool, away <-chan struct{}) (int, error) {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	f := h.format()
	kept := len(h.partial)
	src := p
	if kept > 0 {
		src = append(h.partial[:kept:kept], p...)
	}
	frames, used := f.Convert(h.buf[:0], src)
	h.buf = frames
	n, err := h.s.write(frames, now, away)
	if took := n * f.FrameBytes(); took < used { // the rest was not taken
		if took == 0 {
			if err == nil {
				err = syscall.EAGAIN
			}
			return 0, err
		}
		h.partial = h.partial[:0]
		return took - kept, nil
	}
	h.partial = append(h.partial[:0], src[used:]...)
	return len(p), nil
}

// Close plays out what was written, then lets the stream go.
func (h *handle) Close() error {
	h.once.Do(func() {
		h.s.drain(nil)
		h.s.close()
	})
	return nil
}

// Poll: writable while a fragment fits (proc's Poller).
func (h *handle) Poll() (int16, <-chan struct{}) {
	ok, ch := h.s.writable()
	if ok {
		return pollOut, ch
	}
	return 0, ch
}
