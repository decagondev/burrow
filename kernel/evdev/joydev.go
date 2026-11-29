package evdev

// joydev.go - /dev/input/jsN (W40-S03): Linux's older joystick interface
// over a Pad. Each open file reads struct js_event (u32 time in ms, s16
// value, u8 type, u8 number); its first events are the state of every
// button and axis when it is first read, marked JS_EVENT_INIT. Axes are numbered in code order
// and scaled from their range to -32767..32767 around its middle; buttons
// are numbered as Linux's joydev numbers them (BTN_MISC and up, then the
// keys below). The ioctls are JSIOCGVERSION, JSIOCGAXES, JSIOCGBUTTONS,
// JSIOCGNAME, JSIOCGAXMAP and JSIOCGBTNMAP. Never blocks the pad.
// Layouts: <linux/joystick.h>.

import (
	"encoding/binary"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/fs/devfs"
)

const (
	jsEventSize   = 8
	jsEventButton = 0x01
	jsEventAxis   = 0x02
	jsEventInit   = 0x80
	jsVersion     = 0x020100

	jsiocgversion = 0x80046a01
	jsiocgaxes    = 0x80016a11
	jsiocgbuttons = 0x80016a12
	jsiocgaxmap   = 0x80406a32 // __u8[ABS_CNT]
	jsiocgbtnmap  = 0x84006a34 // __u16[KEY_MAX - BTN_MISC + 1]
	jsNameNr      = 0x80006a13 // JSIOCGNAME(len), the size in bits 16-29
	jsAxisRange   = 32767
)

// Joydev is a Pad's joystick view.
type Joydev struct {
	pad     *Pad
	axes    []absAxis // in code order
	buttons []uint16  // in joydev's order
	mu      sync.Mutex
	opens   map[*jsHandle]bool
	gone    atomic.Bool
}

func newJoydev(p *Pad) *Joydev {
	j := &Joydev{pad: p, axes: p.id.abs, opens: map[*jsHandle]bool{}}
	for _, k := range p.id.keys {
		if k >= btnMisc {
			j.buttons = append(j.buttons, k)
		}
	}
	for _, k := range p.id.keys {
		if k < btnMisc {
			j.buttons = append(j.buttons, k)
		}
	}
	return j
}

// scaleAxis is joydev's default correction: the range's middle is 0 and its
// ends are -32767 and 32767.
func scaleAxis(a absAxis, v int32) int16 {
	if a.max <= a.min {
		return 0
	}
	mid := (int64(a.min) + int64(a.max)) / 2
	s := (int64(v) - mid) * 2 * jsAxisRange / (int64(a.max) - int64(a.min))
	return int16(max(-jsAxisRange, min(jsAxisRange, s)))
}

func jsEvent(t time.Duration, value int16, typ, number uint8) []byte {
	b := make([]byte, jsEventSize)
	binary.LittleEndian.PutUint32(b, uint32(t/time.Millisecond))
	binary.LittleEndian.PutUint16(b[4:], uint16(value))
	b[6], b[7] = typ, number
	return b
}

// feed turns one evdev event into a js_event for every open file.
func (j *Joydev) feed(t time.Duration, typ, code uint16, value int32) {
	var ev []byte
	switch typ {
	case EvKey:
		if value == 2 {
			return // autorepeat
		}
		for i, b := range j.buttons {
			if b == code {
				ev = jsEvent(t, int16(min(value, 1)), jsEventButton, uint8(i))
			}
		}
	case EvAbs:
		for i, a := range j.axes {
			if a.code == code {
				ev = jsEvent(t, scaleAxis(a, value), jsEventAxis, uint8(i))
			}
		}
	}
	if ev == nil {
		return
	}
	j.mu.Lock()
	for h := range j.opens {
		h.push(ev)
	}
	j.mu.Unlock()
}

func (j *Joydev) remove() {
	j.mu.Lock()
	j.gone.Store(true)
	for h := range j.opens {
		h.push(nil)
	}
	j.mu.Unlock()
}

// initEvents is the device's state now, as JS_EVENT_INIT events.
func (j *Joydev) initEvents() []byte {
	down, abs := j.pad.state()
	t := j.pad.clock()
	var out []byte
	for i, b := range j.buttons {
		v := int16(0)
		if down[b] {
			v = 1
		}
		out = append(out, jsEvent(t, v, jsEventButton|jsEventInit, uint8(i))...)
	}
	for i, a := range j.axes {
		out = append(out, jsEvent(t, scaleAxis(a, abs[a.code]), jsEventAxis|jsEventInit, uint8(i))...)
	}
	return out
}

// Open gives the file its queue; its first read starts with the device's
// state then, as Linux's joydev makes its startup events when read.
func (j *Joydev) Open() (devfs.Device, error) {
	h := &jsHandle{j: j, changed: make(chan struct{}), startup: true}
	j.mu.Lock()
	j.opens[h] = true
	j.mu.Unlock()
	return h, nil
}

func (j *Joydev) Read([]byte) (int, error)  { return 0, syscall.EAGAIN }
func (j *Joydev) Write([]byte) (int, error) { return 0, syscall.EINVAL }

type jsHandle struct {
	j       *Joydev
	mu      sync.Mutex
	queue   []byte
	changed chan struct{}
	startup bool // the INIT events are still to come
}

// push queues ev (nil only wakes readers) unless the queue is full.
func (h *jsHandle) push(ev []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.queue)+len(ev) <= queueEvents*jsEventSize {
		h.queue = append(h.queue, ev...)
	}
	close(h.changed)
	h.changed = make(chan struct{})
}

func (h *jsHandle) isGone() bool { return h.j.gone.Load() }

func (h *jsHandle) Read(b []byte) (int, error) { return h.ReadCancel(b, nil) }

// ReadCancel returns whole events, waiting for one (EINVAL if b holds none).
func (h *jsHandle) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	if len(b) < jsEventSize {
		return 0, syscall.EINVAL
	}
	h.mu.Lock()
	start := h.startup
	h.startup = false
	h.mu.Unlock()
	if start {
		init := h.j.initEvents() // not under h.mu: it takes the pad's lock
		h.mu.Lock()
		h.queue = append(init, h.queue...)
		h.mu.Unlock()
	}
	for {
		if h.isGone() {
			return 0, syscall.ENODEV
		}
		h.mu.Lock()
		if len(h.queue) > 0 {
			n := min(len(b)/jsEventSize*jsEventSize, len(h.queue))
			copy(b, h.queue[:n])
			h.queue = h.queue[n:]
			h.mu.Unlock()
			return n, nil
		}
		ch := h.changed
		h.mu.Unlock()
		select {
		case <-ch:
		case <-cancel:
			return 0, syscall.EINTR
		}
	}
}

func (h *jsHandle) Write([]byte) (int, error) { return 0, syscall.EINVAL }

func (h *jsHandle) Poll() (int16, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.j.gone.Load() {
		return 0x18, h.changed
	}
	if len(h.queue) > 0 || h.startup {
		return 0x1, h.changed
	}
	return 0, h.changed
}

func (h *jsHandle) Close() error {
	h.j.mu.Lock()
	delete(h.j.opens, h)
	h.j.mu.Unlock()
	return nil
}

func (h *jsHandle) Ioctl(req, arg uint64, _, out func(va uint64, b []byte) error) (int64, error) {
	j := h.j
	switch req {
	case jsiocgversion:
		return 0, out(arg, binary.LittleEndian.AppendUint32(nil, jsVersion))
	case jsiocgaxes:
		return 0, out(arg, []byte{uint8(len(j.axes))})
	case jsiocgbuttons:
		return 0, out(arg, []byte{uint8(len(j.buttons))})
	case jsiocgaxmap:
		m := make([]byte, absMaxCode+1)
		for i, a := range j.axes {
			m[i] = uint8(a.code)
		}
		return 0, out(arg, m)
	case jsiocgbtnmap:
		m := make([]byte, (keyMax-btnMisc+1)*2)
		for i, b := range j.buttons {
			binary.LittleEndian.PutUint16(m[2*i:], b)
		}
		return 0, out(arg, m)
	}
	if req&^(0x3FFF<<16) == jsNameNr {
		size := int(req >> 16 & 0x3FFF)
		name := append([]byte(j.pad.id.name), 0)
		if len(name) > size {
			name = name[:size]
		}
		return int64(len(name)), out(arg, name)
	}
	return 0, syscall.ENOTTY
}
