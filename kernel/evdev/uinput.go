package evdev

// uinput.go - /dev/uinput (W40-S03, E40.F02): a program makes an input
// device, Linux's way. On an open file it names the event types and codes
// (UI_SET_EVBIT, _KEYBIT, _RELBIT, _ABSBIT; the rest are taken and
// ignored), the device (UI_DEV_SETUP, or the old struct uinput_user_dev
// written before creation) and each axis's range (UI_ABS_SETUP), then
// UI_DEV_CREATE makes a Pad with /dev/input/eventN (and jsN for a
// joystick) through a Registry; struct input_event written to the file
// are the device's events. UI_DEV_DESTROY or the last close removes it.
// Force feedback is not served: a read waits for requests that never come.
// The smokes make their gamepad this way (QEMU has no emulated one).
// Layouts: <linux/uinput.h>.

import (
	"bytes"
	"encoding/binary"
	"sync"
	"syscall"
	"time"

	"burrow/kernel/driver"
	"burrow/kernel/fs/devfs"
)

const (
	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiDevSetup   = 0x405c5503 // struct uinput_setup, 92 bytes
	uiAbsSetup   = 0x401c5504 // struct uinput_abs_setup, 28 bytes
	uiSetEvBit   = 0x40045564
	uiSetKeyBit  = 0x40045565
	uiSetRelBit  = 0x40045566
	uiSetAbsBit  = 0x40045567
	uiSetPhys    = 0x4008556c
	uiGetVersion = 0x8004552d
	uiSysNameNr  = 0x8000552c // UI_GET_SYSNAME(len), the size in bits 16-29
	uiVersion    = 5
	uiSetupBytes = 92
	uiAbsBytes   = 28
	uiNameBytes  = 80
	uiUserDev    = 1116 // struct uinput_user_dev: name, id, ff_effects_max, four s32[64]
	uiSetFirst   = 0x40045564
	uiSetLast    = 0x4004556e // UI_SET_PROPBIT
	absCount     = 64
)

// Registry gives a run-time device its /dev names and takes them away.
type Registry interface {
	Add(p *Pad) (sysname string)
	Remove(p *Pad)
}

// UInput is /dev/uinput.
type UInput struct {
	reg   Registry
	clock func() time.Duration
}

// NewUInput makes the device file; reg names the devices it makes.
func NewUInput(reg Registry, clock func() time.Duration) *UInput {
	return &UInput{reg: reg, clock: clock}
}

// Open gives each open file a device of its own to describe.
func (u *UInput) Open() (devfs.Device, error) {
	return &uiHandle{u: u, abs: map[uint16]driver.Axis{}, keys: map[uint16]bool{}, rels: map[uint16]bool{}}, nil
}

func (u *UInput) Read([]byte) (int, error)  { return 0, syscall.EAGAIN }
func (u *UInput) Write([]byte) (int, error) { return 0, syscall.EINVAL }

type uiHandle struct {
	u          *UInput
	mu         sync.Mutex
	info       driver.PadInfo
	keys, rels map[uint16]bool
	abs        map[uint16]driver.Axis
	absBit     map[uint16]bool
	pad        *Pad
	sysname    string
}

func cString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// create makes the device from what the file was told (h.mu held).
func (h *uiHandle) create() error {
	if h.pad != nil || h.info.Name == "" {
		return syscall.EINVAL
	}
	info := h.info
	for k := range h.keys {
		info.Keys = append(info.Keys, k)
	}
	for r := range h.rels {
		info.Rels = append(info.Rels, r)
	}
	for c := range h.absBit {
		a, ok := h.abs[c]
		if !ok {
			a = driver.Axis{Code: c}
		}
		info.Abs = append(info.Abs, a)
	}
	if info.Bus == 0 {
		info.Bus = busVirtual
	}
	h.pad = NewPad(h.u.clock, info)
	h.sysname = h.u.reg.Add(h.pad)
	return nil
}

func (h *uiHandle) destroy() {
	if h.pad != nil {
		h.u.reg.Remove(h.pad)
		h.pad.Remove()
		h.pad, h.sysname = nil, ""
	}
}

func (h *uiHandle) Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	le := binary.LittleEndian
	switch req {
	case uiDevCreate:
		return 0, h.create()
	case uiDevDestroy:
		if h.pad == nil {
			return 0, syscall.EINVAL
		}
		h.destroy()
		return 0, nil
	case uiGetVersion:
		return 0, out(arg, le.AppendUint32(nil, uiVersion))
	case uiDevSetup:
		b := make([]byte, uiSetupBytes)
		if err := in(arg, b); err != nil {
			return 0, err
		}
		h.info.Bus, h.info.Vendor, h.info.Product, h.info.Version = le.Uint16(b), le.Uint16(b[2:]), le.Uint16(b[4:]), le.Uint16(b[6:])
		h.info.Name = cString(b[8 : 8+uiNameBytes])
		return 0, nil
	case uiAbsSetup:
		b := make([]byte, uiAbsBytes)
		if err := in(arg, b); err != nil {
			return 0, err
		}
		code := le.Uint16(b)
		if code >= absCount {
			return 0, syscall.EINVAL
		}
		i := func(off int) int32 { return int32(le.Uint32(b[off:])) }
		h.abs[code] = driver.Axis{Code: code, Min: i(8), Max: i(12), Fuzz: i(16), Flat: i(20), Res: i(24)}
		return 0, nil
	case uiSetPhys:
		b := make([]byte, 64)
		in(arg, b)
		h.info.Phys = cString(b)
		return 0, nil
	}
	if req >= uiSetFirst && req <= uiSetLast && req&0xFFFF0000 == 0x40040000 {
		if h.pad != nil {
			return 0, syscall.EINVAL // set before creation only
		}
		code := uint16(arg)
		switch req {
		case uiSetKeyBit:
			h.keys[code] = code <= keyMax
		case uiSetRelBit:
			h.rels[code] = true
		case uiSetAbsBit:
			if h.absBit == nil {
				h.absBit = map[uint16]bool{}
			}
			h.absBit[code] = code < absCount
		}
		return 0, nil // UI_SET_EVBIT and the rest: the codes say enough
	}
	if req&^(0x3FFF<<16) == uiSysNameNr && h.pad != nil {
		size := int(req >> 16 & 0x3FFF)
		name := append([]byte(h.sysname), 0)
		if len(name) > size {
			return 0, syscall.EINVAL
		}
		return int64(len(name)), out(arg, name)
	}
	return 0, syscall.ENOTTY
}

// Write takes the old struct uinput_user_dev before creation, events after.
func (h *uiHandle) Write(b []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	le := binary.LittleEndian
	if h.pad == nil {
		if len(b) < uiUserDev {
			return 0, syscall.EINVAL
		}
		h.info.Name = cString(b[:uiNameBytes])
		h.info.Bus, h.info.Vendor = le.Uint16(b[80:]), le.Uint16(b[82:])
		h.info.Product, h.info.Version = le.Uint16(b[84:]), le.Uint16(b[86:])
		arr := func(n, i int) int32 { return int32(le.Uint32(b[92+n*4*absCount+4*i:])) }
		for i := range absCount {
			h.abs[uint16(i)] = driver.Axis{Code: uint16(i), Max: arr(0, i), Min: arr(1, i), Fuzz: arr(2, i), Flat: arr(3, i)}
		}
		return len(b), nil
	}
	if len(b) < EventSize {
		return 0, syscall.EINVAL
	}
	n := len(b) / EventSize * EventSize
	for off := 0; off < n; off += EventSize {
		e := b[off : off+EventSize]
		h.pad.Feed(le.Uint16(e[16:]), le.Uint16(e[18:]), int32(le.Uint32(e[20:])))
	}
	return n, nil
}

func (h *uiHandle) WriteCancel(b []byte, _ <-chan struct{}) (int, error) { return h.Write(b) }

func (h *uiHandle) Read(b []byte) (int, error) { return h.ReadCancel(b, nil) }

// ReadCancel waits for force feedback requests, which never come.
func (h *uiHandle) ReadCancel(_ []byte, cancel <-chan struct{}) (int, error) {
	<-cancel
	return 0, syscall.EINTR
}

func (h *uiHandle) Poll() (int16, <-chan struct{}) { return 0x4, nil } // POLLOUT

func (h *uiHandle) Close() error {
	h.mu.Lock()
	h.destroy()
	h.mu.Unlock()
	return nil
}
