package ps2

import (
	"burrow/kernel/evdev"
	"burrow/kernel/keymap"
)

// Decoder turns scancode set 1 bytes (what the 8042 delivers with
// translation on) into the bytes a terminal would send: characters in UTF-8,
// control codes for ctrl+letter, ANSI escapes for the arrow and editing
// keys. The layout, dead keys and Compose are kernel/keymap's (W56-S02). It
// is pure and keeps only the keyboard's state, so it is tested byte by byte
// on the host.
type Decoder struct {
	keys keymap.Typist
	e0   bool // the previous byte was the 0xE0 prefix
}

const (
	prefixE0  = 0xE0
	releaseFl = 0x80

	scLShift     = 0x2A
	scFakeRShift = 0x36
)

// Keys after an 0xE0 prefix.
var extended = map[byte]string{
	0x1C: "\r", 0x35: "/",
	0x48: "\x1b[A", 0x50: "\x1b[B", 0x4D: "\x1b[C", 0x4B: "\x1b[D",
	0x47: "\x1b[H", 0x4F: "\x1b[F", 0x53: "\x1b[3~",
	0x52: "\x1b[2~", 0x49: "\x1b[5~", 0x51: "\x1b[6~", // Insert, PageUp, PageDown as Linux's console (W51-S01)
}

// Feed takes one byte from the keyboard and returns what it types (often
// nothing: releases, modifiers, prefixes).
func (d *Decoder) Feed(sc byte) []byte {
	if sc == prefixE0 {
		d.e0 = true
		return nil
	}
	ext := d.e0
	d.e0 = false
	down, code := sc&releaseFl == 0, sc&^releaseFl
	if ext {
		if code == scLShift || code == scFakeRShift {
			return nil // fake shifts around print screen and friends
		}
		if s, ok := extended[code]; ok {
			if !down {
				return nil
			}
			return []byte(s)
		}
	}
	return []byte(d.keys.Key(int(evdev.KeyCode(ext, code)), down))
}

// Encode is the inverse of Feed for one character on the layout in use: the
// set 1 bytes a keyboard sends to type c (press and release, wrapped in
// shift when the character needs it). nil if no key types c so. For
// simulators and tests.
func Encode(c byte) []byte {
	for _, shift := range []bool{false, true} {
		for code := byte(1); code < releaseFl; code++ {
			var d Decoder
			if shift {
				d.Feed(scLShift)
			}
			if string(d.Feed(code)) != string(rune(c)) {
				continue
			}
			if shift {
				return []byte{scLShift, code, code | releaseFl, scLShift | releaseFl}
			}
			return []byte{code, code | releaseFl}
		}
	}
	return nil
}
