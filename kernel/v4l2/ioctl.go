// ioctl.go - the questions about a camera: what it is, its formats, sizes
// and rates, and choosing one. Buffers are in buffers.go, controls in
// controls.go. A structure is copied in whole, answered and copied out.
package v4l2

import (
	"syscall"
)

type copyFn = func(va uint64, b []byte) error

// answers has what each request does with its structure.
var answers = map[uint64]func(h *handle, b []byte) error{
	queryCap: (*handle).queryCap, enumFmt: (*handle).enumFmt, getFmt: (*handle).getFmt,
	setFmt: (*handle).setFmt, tryFmt: (*handle).tryFmt, getParm: (*handle).getParm, setParm: (*handle).setParm,
	enumInput: enumInputs, getInput: func(*handle, []byte) error { return nil }, setInput: chooseInput,
	enumSizes: (*handle).enumSizes, enumIntervals: (*handle).enumIntervals,
	getPriority: (*handle).getPriority, setPriority: (*handle).setPriority, queryExtCtrl: (*handle).queryExtCtrl,
	subscribe: (*handle).subscribe, unsubscribe: (*handle).unsubscribe, dqEvent: (*handle).dqEvent,
	reqBufs: (*handle).reqBufs, queryBuf: (*handle).queryBuf, qBuf: (*handle).qBuf, dqBuf: (*handle).dqBuf,
	streamOn: (*handle).streamOn, streamOff: (*handle).streamOff,
	queryCtrl: (*handle).queryCtrl, queryMenu: (*handle).queryMenu, getCtrl: (*handle).getCtrl, setCtrl: (*handle).setCtrl,
}

// Ioctl answers a request (proc.Ioctler).
func (h *handle) Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	if h.d.isGone() {
		return 0, syscall.ENODEV
	}
	if changes[req] && !h.mayChange() {
		return 0, syscall.EBUSY
	}
	if req == getExtCtrls || req == setExtCtrls || req == tryExtCtrls {
		return 0, h.extCtrls(req, arg, in, out)
	}
	answer, ok := answers[req]
	if !ok {
		return 0, syscall.ENOTTY
	}
	b := make([]byte, req>>16&0x3FFF) // the structure's size is in the number, and which way it goes
	if req>>30&1 != 0 {
		if err := in(arg, b); err != nil {
			return 0, err
		}
	}
	if err := answer(h, b); err != nil {
		return 0, err
	}
	if req>>31&1 != 0 {
		return 0, out(arg, b)
	}
	return 0, nil
}

// IoctlWaits says that a program that did not ask for O_NONBLOCK waits
// for this request instead of being told EAGAIN (proc's waitingIoctler).
func (h *handle) IoctlWaits(req uint64) bool { return req == dqBuf || req == dqEvent }

func (h *handle) queryCap(b []byte) error {
	text(b[:16], "uvcvideo")
	text(b[16:48], h.d.cam.Name())
	text(b[48:80], h.d.cam.Where())
	le.PutUint32(b[80:], kernelVersion)
	const caps = capCapture | capExtFormat | capStreaming
	le.PutUint32(b[84:], caps|capDeviceCaps)
	le.PutUint32(b[88:], caps)
	return nil
}

func (h *handle) enumFmt(b []byte) error {
	i, fs := le.Uint32(b), h.d.cam.Formats()
	if le.Uint32(b[4:]) != typeCapture || int(i) >= len(fs) {
		return syscall.EINVAL
	}
	clear(b[8:])
	if fs[i].Compressed {
		le.PutUint32(b[8:], fmtCompressed)
	}
	text(b[12:44], fs[i].Name)
	le.PutUint32(b[44:], fs[i].FourCC)
	return nil
}

// putFmt writes m as a struct v4l2_pix_format.
func (h *handle) putFmt(b []byte, m Mode) {
	f := h.d.cam.Formats()[m.Format]
	s := f.Sizes[m.Size]
	clear(b[8:])
	for i, v := range []uint32{uint32(s.Width), uint32(s.Height), f.FourCC, fieldNone, uint32(s.Width * f.RowBytes),
		uint32(s.Bytes), colorSRGB, privMagic} {
		le.PutUint32(b[8+4*i:], v)
	}
}

func (h *handle) getFmt(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	h.putFmt(b, h.d.current())
	return nil
}

// near is the mode closest to what a program asks for: its format, or the
// first, and the size that differs least in area.
func (h *handle) near(b []byte) Mode {
	w, ht, cc := int(min(le.Uint32(b[8:]), 1<<15)), int(min(le.Uint32(b[12:]), 1<<15)), le.Uint32(b[16:])
	var m Mode
	fs := h.d.cam.Formats()
	for i, f := range fs {
		if f.FourCC == cc {
			m.Format = i
			break
		}
	}
	best := -1
	for i, s := range fs[m.Format].Sizes {
		both := min(w, s.Width) * min(ht, s.Height)
		if off := w*ht + s.Width*s.Height - 2*both; best < 0 || off < best {
			best, m.Size = off, i
		}
	}
	s := fs[m.Format].Sizes[m.Size]
	m.Rate = nearest(s, h.d.current().Rate)
	return m
}

// nearest is the rate of s closest to want.
func nearest(s Size, want uint32) uint32 {
	if len(s.Rates) == 0 {
		return s.Default
	}
	best := s.Rates[0]
	for _, r := range s.Rates {
		if apart(r, want) < apart(best, want) {
			best = r
		}
	}
	return best
}

func apart(a, b uint32) uint32 { return max(a, b) - min(a, b) }

func (h *handle) tryFmt(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	h.putFmt(b, h.near(b))
	return nil
}

func (h *handle) setFmt(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	m := h.near(b)
	if err := h.d.claim(h); err != nil {
		return err
	}
	if h.hasBuffers() {
		return syscall.EBUSY
	}
	h.d.setMode(m)
	h.putFmt(b, m)
	return nil
}

func (h *handle) getParm(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	clear(b[4:])
	le.PutUint32(b[4:], capTimePerFrame)
	num, den := fraction(h.d.current().Rate)
	le.PutUint32(b[12:], num)
	le.PutUint32(b[16:], den)
	return nil
}

func (h *handle) setParm(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	if err := h.d.claim(h); err != nil {
		return err
	}
	if h.streaming() {
		return syscall.EBUSY
	}
	m := h.d.current()
	s := h.d.cam.Formats()[m.Format].Sizes[m.Size]
	m.Rate = nearest(s, s.Default)
	if num, den := uint64(le.Uint32(b[12:])), uint64(le.Uint32(b[16:])); num != 0 && den != 0 {
		m.Rate = nearest(s, uint32(min(num*unitsPerSecond/den, 1<<32-1)))
	}
	h.d.setMode(m)
	return h.getParm(b)
}

// fraction is a time between pictures in seconds, in its lowest terms;
// 333333 is a thirtieth, as Linux says it (uvc_simplify_fraction).
func fraction(rate uint32) (num, den uint32) {
	if rate == 0 {
		return 0, 1
	}
	if fps := (unitsPerSecond + rate/2) / rate; fps > 0 && apart(unitsPerSecond/fps, rate) <= 1 {
		return 1, fps
	}
	a, b := rate, uint32(unitsPerSecond)
	for b != 0 {
		a, b = b, a%b
	}
	return rate / a, unitsPerSecond / a
}

func enumInputs(_ *handle, b []byte) error {
	if le.Uint32(b) != 0 {
		return syscall.EINVAL
	}
	clear(b)
	text(b[4:36], "Camera 1")
	le.PutUint32(b[36:], inputCamera)
	return nil
}

func chooseInput(_ *handle, b []byte) error {
	if le.Uint32(b) != 0 {
		return syscall.EINVAL
	}
	return nil
}

func (h *handle) format(cc uint32) (Format, bool) {
	for _, f := range h.d.cam.Formats() {
		if f.FourCC == cc {
			return f, true
		}
	}
	return Format{}, false
}

func (h *handle) enumSizes(b []byte) error {
	f, ok := h.format(le.Uint32(b[4:]))
	i := le.Uint32(b)
	if !ok || int(i) >= len(f.Sizes) {
		return syscall.EINVAL
	}
	clear(b[8:])
	le.PutUint32(b[8:], discrete)
	le.PutUint32(b[12:], uint32(f.Sizes[i].Width))
	le.PutUint32(b[16:], uint32(f.Sizes[i].Height))
	return nil
}

func (h *handle) enumIntervals(b []byte) error {
	f, ok := h.format(le.Uint32(b[4:]))
	if !ok {
		return syscall.EINVAL
	}
	i, w, ht := le.Uint32(b), int(le.Uint32(b[8:])), int(le.Uint32(b[12:]))
	for _, s := range f.Sizes {
		if s.Width != w || s.Height != ht {
			continue
		}
		if int(i) >= len(s.Rates) {
			return syscall.EINVAL
		}
		clear(b[16:])
		num, den := fraction(s.Rates[i])
		le.PutUint32(b[16:], discrete)
		le.PutUint32(b[20:], num)
		le.PutUint32(b[24:], den)
		return nil
	}
	return syscall.EINVAL
}
