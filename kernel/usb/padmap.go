// padmap.go maps a parsed HID report (report.go) to evdev (W40-S03): the
// codes a gamepad or joystick sends, as Linux's hid-input chooses them, and
// a Decoder that turns each report into the events for what changed. Pure.
package usb

import "burrow/kernel/driver"

// evdev types and codes (<linux/input-event-codes.h>).
const (
	evKey     = 1
	evAbs     = 3
	absHat0X  = 0x10
	absHat0Y  = 0x11
	btnJoy    = 0x120
	btnPad    = 0x130
	btnDpadUp = 0x220
	btnHappy  = 0x2C0
	busUSB    = 0x03
)

// desktopAbs maps Generic Desktop usages to their ABS_ codes.
var desktopAbs = map[uint16]uint16{0x30: 0, 0x31: 1, 0x32: 2, 0x33: 3, 0x34: 4, 0x35: 5, 0x36: 6, 0x37: 7, 0x38: 8}

// desktopDpad maps the D-pad usages (up, down, right, left) to BTN_DPAD_*.
var desktopDpad = map[uint16]uint16{0x90: btnDpadUp, 0x91: btnDpadUp + 1, 0x92: btnDpadUp + 3, 0x93: btnDpadUp + 2}

// hatDirs is a hat switch's eight directions from north, clockwise.
var hatDirs = [8][2]int32{{0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}}

// code is a field's evdev type and code (0, 0: skipped).
func (r Report) code(f Field) (typ, code uint16) {
	switch {
	case f.Page == pageDesktop && f.Usage == usageHat:
		return evAbs, absHat0X
	case f.Page == pageDesktop:
		if c, ok := desktopAbs[f.Usage]; ok {
			return evAbs, c
		}
		if c, ok := desktopDpad[f.Usage]; ok {
			return evKey, c
		}
	case f.Page == pageButton && f.Usage >= 1:
		n := f.Usage - 1
		switch {
		case n > 0x27:
			return 0, 0
		case n >= 0x10:
			return evKey, btnHappy + n - 0x10
		case r.Application == usagePad:
			return evKey, btnPad + n
		default:
			return evKey, btnJoy + n
		}
	}
	return 0, 0
}

// Info is the PadInfo the device's fields make, named and numbered.
func (r Report) Info(name string, vendor, product, version uint16) driver.PadInfo {
	info := driver.PadInfo{Name: name, Phys: "usb/input0", Bus: busUSB, Vendor: vendor, Product: product, Version: version}
	seen := map[[2]uint16]bool{}
	for _, f := range r.Fields {
		typ, code := r.code(f)
		if typ == 0 || seen[[2]uint16{typ, code}] {
			continue
		}
		seen[[2]uint16{typ, code}] = true
		switch {
		case typ == evAbs && code == absHat0X:
			info.Abs = append(info.Abs, driver.Axis{Code: absHat0X, Min: -1, Max: 1}, driver.Axis{Code: absHat0Y, Min: -1, Max: 1})
		case typ == evAbs:
			info.Abs = append(info.Abs, driver.Axis{Code: code, Min: f.LogMin, Max: f.LogMax, Flat: (f.LogMax - f.LogMin) / 32})
		default:
			info.Keys = append(info.Keys, code)
		}
	}
	return info
}

// Decoder keeps the last value of each event it sent.
type Decoder struct {
	r    Report
	last map[[2]uint16]int32
}

func NewDecoder(r Report) *Decoder { return &Decoder{r: r, last: map[[2]uint16]int32{}} }

// bitsAt reads size bits at bit off of b, least significant first.
func bitsAt(b []byte, off, size int) (uint32, bool) {
	if size <= 0 || size > 32 || off+size > len(b)*8 {
		return 0, false
	}
	var v uint32
	for k := 0; k < size; k++ {
		if b[(off+k)/8]>>((off+k)%8)&1 != 0 {
			v |= 1 << k
		}
	}
	return v, true
}

// Feed takes one report and calls emit for each event of what changed,
// then a SYN_REPORT if anything did.
func (d *Decoder) Feed(rep []byte, emit func(typ, code uint16, value int32)) {
	id := uint8(0)
	if d.r.HasIDs {
		if len(rep) == 0 {
			return
		}
		id, rep = rep[0], rep[1:]
	}
	changed := false
	send := func(typ, code uint16, v int32) {
		k := [2]uint16{typ, code}
		if old, ok := d.last[k]; ok && old == v {
			return
		}
		d.last[k] = v
		emit(typ, code, v)
		changed = true
	}
	for _, f := range d.r.Fields {
		if f.ReportID != id {
			continue
		}
		u, ok := bitsAt(rep, f.Bit, f.Size)
		if !ok {
			continue
		}
		v := int32(u)
		if f.LogMin < 0 && f.Size < 32 && u&(1<<(f.Size-1)) != 0 {
			v = int32(u) - 1<<f.Size // a signed field
		}
		typ, code := d.r.code(f)
		switch {
		case typ == evAbs && code == absHat0X:
			x, y := hat(f, v)
			send(evAbs, absHat0X, x)
			send(evAbs, absHat0Y, y)
		case typ == evAbs:
			send(evAbs, code, v)
		case typ == evKey:
			send(evKey, code, min(v, 1))
		}
	}
	if changed {
		emit(0, 0, 0)
	}
}

// hat is a hat switch's value as x and y in -1..1: eight directions, or
// four when its range has four values; outside the range it is centred.
func hat(f Field, v int32) (x, y int32) {
	n := f.LogMax - f.LogMin + 1
	i := v - f.LogMin
	if i < 0 || i >= n || (n != 8 && n != 4) {
		return 0, 0
	}
	if n == 4 {
		i *= 2
	}
	return hatDirs[i][0], hatDirs[i][1]
}
