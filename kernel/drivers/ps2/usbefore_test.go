package ps2

// usbefore_test.go - the console's US decoder as it was from W7 to W55, kept
// as the reference for TestUSAsBefore: the table-driven one (W56-S02) must
// type the same bytes for the same scancodes.

type usBefore struct {
	lshift, rshift, lctrl, rctrl, caps bool
	e0                                 bool
}

const (
	scLCtrl  = 0x1D
	scRShift = 0x36
	scCaps   = 0x3A
)

// Make codes 0x00-0x39 (US layout); "" = no character (modifiers, unknown).
var plain = [0x3A]string{
	0x01: "\x1b", 0x02: "1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "-", "=", "\x7f", "\t",
	0x10: "q", "w", "e", "r", "t", "y", "u", "i", "o", "p", "[", "]", "\r",
	0x1E: "a", "s", "d", "f", "g", "h", "j", "k", "l", ";", "'", "`",
	0x2B: "\\", "z", "x", "c", "v", "b", "n", "m", ",", ".", "/",
	0x37: "*", 0x39: " ",
}

var shifted = [0x3A]string{
	0x01: "\x1b", 0x02: "!", "@", "#", "$", "%", "^", "&", "*", "(", ")", "_", "+", "\x7f", "\t",
	0x10: "Q", "W", "E", "R", "T", "Y", "U", "I", "O", "P", "{", "}", "\r",
	0x1E: "A", "S", "D", "F", "G", "H", "J", "K", "L", ":", "\"", "~",
	0x2B: "|", "Z", "X", "C", "V", "B", "N", "M", "<", ">", "?",
	0x37: "*", 0x39: " ",
}

// Keys after an 0xE0 prefix.
var extendedBefore = map[byte]string{
	0x1C: "\r", 0x35: "/",
	0x48: "\x1b[A", 0x50: "\x1b[B", 0x4D: "\x1b[C", 0x4B: "\x1b[D",
	0x47: "\x1b[H", 0x4F: "\x1b[F", 0x53: "\x1b[3~",
	0x52: "\x1b[2~", 0x49: "\x1b[5~", 0x51: "\x1b[6~", // Insert, PageUp, PageDown as Linux's console (W51-S01)
}

// Feed takes one byte from the keyboard and returns what it types (often
// nothing: releases, modifiers, prefixes).
func (d *usBefore) Feed(sc byte) []byte {
	if sc == prefixE0 {
		d.e0 = true
		return nil
	}
	ext := d.e0
	d.e0 = false
	release := sc&releaseFl != 0
	code := sc &^ releaseFl

	switch {
	case code == scLCtrl && ext:
		d.rctrl = !release
		return nil
	case code == scLCtrl:
		d.lctrl = !release
		return nil
	case ext && (code == scLShift || code == scRShift):
		return nil // fake shifts around print screen and friends
	case code == scLShift:
		d.lshift = !release
		return nil
	case code == scRShift:
		d.rshift = !release
		return nil
	case code == scCaps:
		if !release {
			d.caps = !d.caps
		}
		return nil
	case release:
		return nil
	case ext:
		return []byte(extendedBefore[code])
	case int(code) >= len(plain):
		return nil
	}

	s := plain[code]
	isLetter := len(s) == 1 && s[0] >= 'a' && s[0] <= 'z'
	shift := d.lshift || d.rshift
	if isLetter && d.caps {
		shift = !shift
	}
	if shift {
		s = shifted[code]
	}
	if (d.lctrl || d.rctrl) && isLetter {
		return []byte{s[0] & 0x1F} // ^A = 1 ... ^Z = 26
	}
	return []byte(s)
}
