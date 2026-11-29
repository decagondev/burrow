package evdev

// pad.go - an event device made at run time (W40-S03, E40.F02): a USB
// gamepad or joystick (kernel/usb's HID driver) or a device a program makes
// through /dev/uinput (uinput.go). It reports what its driver.PadInfo says
// (name, ids, keys, relative and absolute axes with their ranges), queues
// each packet for its readers at SYN_REPORT as the tablet does, and hands
// every event to its joydev view (joydev.go) at once, as Linux's joydev
// does. When the device goes, its readers get ENODEV. Never blocks the
// driver. Layouts: <linux/input.h>.

import (
	"sort"
	"time"

	"burrow/kernel/driver"
)

// Linux's button ranges (<linux/input-event-codes.h>).
const (
	btnMisc     = 0x100
	btnJoystick = 0x120
	btnGamepad  = 0x130
	btnDigi     = 0x140
	btnDpadUp   = 0x220
	btnDpadEnd  = 0x224
	btnHappy    = 0x2C0
	btnHappyEnd = 0x2E8
	keyMax      = 0x2FF
	absMaxCode  = 0x3F
	absWheel    = 0x08
	absGas      = 0x09
)

// Pad is a run-time event device.
type Pad struct {
	core
	pending []byte
	js      *Joydev
}

// NewPad makes the device; clock gives the time stamped on events. Codes
// out of Linux's ranges are dropped.
func NewPad(clock func() time.Duration, info driver.PadInfo) *Pad {
	id := identity{name: info.Name, phys: info.Phys, bus: info.Bus, vendor: info.Vendor, product: info.Product,
		ver: info.Version}
	for _, k := range sortedCodes(info.Keys) {
		if k <= keyMax {
			id.keys = append(id.keys, k)
		}
	}
	id.rels = sortedCodes(info.Rels)
	axes := append([]driver.Axis(nil), info.Abs...)
	sort.Slice(axes, func(i, j int) bool { return axes[i].Code < axes[j].Code })
	for _, a := range axes {
		if a.Code <= absMaxCode {
			id.abs = append(id.abs, absAxis{code: a.Code, min: a.Min, max: a.Max, fuzz: a.Fuzz, flat: a.Flat, res: a.Res})
		}
	}
	p := &Pad{core: newCore(id, clock)}
	if IsJoystick(info) {
		p.js = newJoydev(p)
	}
	return p
}

func sortedCodes(c []uint16) []uint16 {
	out := append([]uint16(nil), c...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	for i := 1; i < len(out); i++ { // without repeats
		if out[i] == out[i-1] {
			out = append(out[:i], out[i+1:]...)
			i--
		}
	}
	return out
}

// IsJoystick: Linux's joydev takes a device with an absolute X, wheel or
// gas axis, or a joystick or gamepad button, and not a tablet (digitizer
// buttons) or a plain mouse.
func IsJoystick(info driver.PadInfo) bool {
	axis, button := false, false
	for _, a := range info.Abs {
		axis = axis || a.Code == AbsX || a.Code == absWheel || a.Code == absGas
	}
	for _, k := range info.Keys {
		if k >= btnDigi && k < btnDigi+0x10 {
			return false
		}
		button = button || k >= btnJoystick && k < btnDigi
	}
	return axis || button
}

// Joydev is the device's /dev/input/jsN view, nil if it is no joystick.
func (p *Pad) Joydev() *Joydev { return p.js }

// Feed takes one event from the device; a SYN_REPORT ends a packet.
func (p *Pad) Feed(typ, code uint16, value int32) {
	p.mu.Lock()
	now := p.clock()
	switch typ {
	case EvKey:
		if value != 0 {
			p.down[code] = true
		} else {
			delete(p.down, code)
		}
	case EvAbs:
		p.absValue[code] = value
	}
	p.pending = append(p.pending, event(now, typ, code, value)...)
	if typ == EvSyn && code == SynReport {
		p.send(p.pending)
		p.pending = nil
	}
	p.mu.Unlock()
	if p.js != nil && typ != EvSyn {
		p.js.feed(now, typ, code, value)
	}
}

// Remove says the device is gone: readers of it and of its joydev view get
// ENODEV.
func (p *Pad) Remove() {
	p.remove()
	if p.js != nil {
		p.js.remove()
	}
}

// Name is the device's name (EVIOCGNAME).
func (p *Pad) Name() string { return p.id.name }

// state is a copy of the keys down and the axes' values, for joydev's
// first events (p.mu taken here).
func (p *Pad) state() (down map[uint16]bool, abs map[uint16]int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	down, abs = map[uint16]bool{}, map[uint16]int32{}
	for k, v := range p.down {
		down[k] = v
	}
	for k, v := range p.absValue {
		abs[k] = v
	}
	return down, abs
}
