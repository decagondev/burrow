// dsp.go - /dev/dsp (W22-S02): the subset of OSS that small programs,
// SDL's dsp driver and ALSA's pcm_oss (W52-S05, GETOPTR) use. Every open is
// a stream of its own in the card's mixer (W60-S02, mix.go). A write waits
// while the program's buffer is full, until the program is called away;
// O_NONBLOCK takes what fits. Close plays out what was written. The first
// read, or the trigger, has the handle listen to the card's microphone
// (W60-S04, mic.go); both ways at once work. The requests are in dspioctl.go,
// the reading in dspread.go. Never touches a card itself: everything goes
// through the mixer and the microphone. Docs: ADR-0022.
package sound

import (
	"io"
	"sync"
	"syscall"

	"burrow/kernel/fs/devfs"
)

const (
	pollIn      = 0x1
	pollOut     = 0x4
	defaultRate = 8000 // OSS's: 8 kHz, unsigned 8-bit, mono
)

// DSPMode is /dev/dsp's: everybody may play, but only root and the group
// (audio, cmd/kernel/initrd.go) may listen to the microphone (W60-S04).
const DSPMode = 0o662

// Output is a card's playback, in its frames (16-bit stereo).
type Output interface {
	SetRate(hz int) int               // the rate the card took
	Write(frames []byte) (int, error) // blocks while the ring is full
	Space() (free, total, size int)   // free and total buffers, bytes in one
	Delay() int                       // bytes written and not yet played
	Drain()                           // returns when everything written has played
	Reset()                           // drops what is queued, and Changed is closed
	Changed() <-chan struct{}         // closed when space frees up
}

// DSP is the /dev/dsp device.
type DSP struct {
	mix *Mix
	mic *Mic // nil: the card only plays
}

func NewDSP(mix *Mix, mic *Mic) *DSP { return &DSP{mix: mix, mic: mic} }

// Open gives each opener a stream of its own (devfs.Opener).
func (d *DSP) Open() (devfs.Device, error) {
	return &handle{s: d.mix.open(), mic: d.mic, f: Format{AFMT_U8, 1}}, nil
}

func (d *DSP) Read([]byte) (int, error)  { return 0, io.EOF }
func (d *DSP) Write([]byte) (int, error) { return 0, syscall.EINVAL }

type handle struct {
	s    *stream
	mic  *Mic
	once sync.Once

	wmu     sync.Mutex // one writer at a time
	partial []byte     // the start of a frame the last write ended in
	buf     []int16

	rmu  sync.Mutex // one reader at a time
	left []byte     // what the last read had no room for

	mu     sync.Mutex // the settings
	ear    *ear       // nil until something reads
	deaf   bool       // SETTRIGGER has input off: only it, or a read, turns it on
	closed bool
	f      Format
	frag   int // SETFRAGMENT's fragment and buffer, program bytes (0: the mixer's)
	ring   int
	blocks int // fragments played at the last GETOPTR
}

func (h *handle) format() Format { h.mu.Lock(); defer h.mu.Unlock(); return h.f }

func (h *handle) Read(p []byte) (int, error)                           { return h.ReadCancel(p, nil) }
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
		h.stopListening(true)
		h.s.drain(nil)
		h.s.close()
	})
	return nil
}

// WaitInput (proc's inputWaiter): somebody polls for input. As on Linux that
// starts the recording, unless the trigger has it off (BUG-0337: PulseAudio
// polls before it ever reads).
func (h *handle) WaitInput(delta int) {
	h.mu.Lock()
	start := delta > 0 && h.ear == nil && !h.deaf
	h.mu.Unlock()
	if start {
		h.listening()
	}
}

// Poll: writable while a fragment fits, readable once something was heard
// (proc's Poller).
func (h *handle) Poll() (int16, <-chan struct{}) {
	rev := int16(0)
	ok, changed := h.s.writable() // before the look at the ear, which wakes the same channel
	if ok {
		rev = pollOut
	}
	if waiting, _ := h.inputs(); waiting > 0 {
		rev |= pollIn
	}
	return rev, changed
}
