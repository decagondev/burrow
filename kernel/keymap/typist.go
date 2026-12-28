package keymap

// typist.go - from key codes to characters: the modifiers held, Caps Lock,
// a dead key or Compose waiting for its letter. A keyboard's decoder has
// one each (drivers/ps2, usb) and asks it for every key; keys that type an
// escape sequence (arrows, Home, F-keys) are the decoder's own.

import "unicode"

// Typist is one keyboard's state. The zero value is ready.
type Typist struct {
	held    [Keys]uint8 // the modifier a key stands for while it is down, +1
	mods    [4]int      // how many keys hold each of Shift, AltGr, Ctrl, Alt
	caps    bool
	dead    Accent // the accent waiting for a letter, if waiting
	waiting bool
	compose int // characters Compose still wants
	first   rune
}

// modifiers the layout may name: Linux's left and right variants, too.
var modifierOf = map[int]int{kgShift: kgShift, kgAltGr: kgAltGr, kgCtrl: kgCtrl, kgAlt: kgAlt,
	4: kgShift, 5: kgShift, 6: kgCtrl, 7: kgCtrl}

// Key takes a key going down or up and returns what it types, as UTF-8.
func (t *Typist) Key(code int, down bool) string {
	if code <= 0 || code >= Keys {
		return ""
	}
	if !down {
		if h := t.held[code]; h != 0 {
			t.held[code] = 0
			t.mods[h-1]--
		}
		return ""
	}
	m := Current()
	plain := m.Entry(0, code)
	switch {
	case plain>>8 == ktShift:
		if g, ok := modifierOf[int(plain&0xFF)]; ok && t.held[code] == 0 {
			t.held[code] = uint8(g + 1)
			t.mods[g]++
		}
		return ""
	case plain == kCaps:
		t.caps = !t.caps
		return ""
	}
	return t.entry(t.lookup(m, code))
}

// table is the modifiers held, without Alt: the console types the same with it.
func (t *Typist) table() int {
	n := 0
	for g := kgShift; g <= kgCtrl; g++ {
		if t.mods[g] > 0 {
			n |= 1 << g
		}
	}
	return n
}

// lookup is the entry the key gives now. A key with nothing under AltGr or
// Ctrl gives what it does without; Ctrl then makes a letter its control code.
func (t *Typist) lookup(m *Map, code int) uint16 {
	n := t.table()
	if v := m.Entry(n, code); v != Hole && n&Ctrl != 0 {
		return v
	}
	ctrl := n&Ctrl != 0
	n &^= Ctrl
	if m.Entry(n, code) == Hole {
		n &^= AltGr
	}
	if t.caps && isLetter(m, n, code) {
		n ^= Shift
	}
	v := m.Entry(n, code)
	if r, ok := character(v); ok && ctrl && r < 0x80 && unicode.IsLetter(r) {
		return k(ktLatin, int(r&0x1F))
	}
	return v
}

// isLetter is whether Caps Lock acts on the key: Linux's KT_LETTER, and
// the letters past Latin-1, which that type cannot hold.
func isLetter(m *Map, n, code int) bool {
	if m.Entry(n, code)>>8 == ktLetter {
		return true
	}
	lower, ok := character(m.Entry(n&^Shift, code))
	upper, ok2 := character(m.Entry(n|Shift, code))
	return ok && ok2 && lower != upper && unicode.ToUpper(lower) == upper
}

// character is the entry's character, if it is one.
func character(v uint16) (rune, bool) {
	switch typ := v >> 8; {
	case typ == ktLatin || typ == ktLetter:
		return rune(v & 0xFF), true
	case typ >= ktTypes:
		return rune(v ^ ucsFlip), true
	}
	return 0, false
}

func (t *Typist) entry(v uint16) string {
	if r, ok := character(v); ok {
		return t.char(r)
	}
	val := int(v & 0xFF)
	switch {
	case v == kEnter:
		return t.char('\r')
	case v == kCompose:
		t.compose, t.waiting = 2, false
	case v == ktPad<<8|padStar:
		return t.char('*')
	case v>>8 == ktDead && val < int(accents):
		return t.accent(Accent(val))
	case v>>8 == ktDead2:
		for a, r := range spacing {
			if int(r) == val {
				return t.accent(Accent(a))
			}
		}
	}
	return ""
}

// accent is a dead key: it waits for a letter; a second one types them both,
// the same one twice types it once.
func (t *Typist) accent(a Accent) string {
	t.compose = 0
	if !t.waiting {
		t.dead, t.waiting = a, true
		return ""
	}
	t.waiting = false
	if t.dead == a {
		return string(alone[a])
	}
	return string(alone[t.dead]) + string(alone[a])
}

// char is a character on its way out: past a waiting accent or Compose.
// A control character (Enter, Escape, Ctrl+C) drops what waits.
func (t *Typist) char(r rune) string {
	switch {
	case r < 0x20 || r == 0x7F:
		t.waiting, t.compose = false, 0
	case t.waiting:
		t.waiting = false
		return string(Accented(t.dead, r))
	case t.compose == 2:
		t.compose, t.first = 1, r
		return ""
	case t.compose == 1:
		t.compose = 0
		if c, ok := Sequence(t.first, r); ok {
			return string(c)
		}
		return "" // as Linux and X: a sequence nobody knows types nothing
	}
	return string(r)
}
