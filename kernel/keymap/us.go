package keymap

// us.go - the layout a boot starts with: US, as Burrow's console has had it
// since W7 and as KDGKBENT has reported it since W16-S02 (TinyX builds its
// X keymap from it). AltGr is a plain Alt here and adds nothing. Only the
// Menu key is newer (W56-S02): it is Compose, in every layout.

func k(typ, val int) uint16 { return uint16(typ<<8 | val) }

// printable are the keys with a character, plain and with Shift (key code:
// "ab": a plain, b shifted). Letters are KT_LETTER (Caps Lock acts on them).
var printable = map[int]string{
	2: "1!", 3: "2@", 4: "3#", 5: "4$", 6: "5%", 7: "6^", 8: "7&", 9: "8*", 10: "9(", 11: "0)",
	12: "-_", 13: "=+", 26: "[{", 27: "]}", 39: ";:", 40: "'\"", 41: "`~", 43: "\\|",
	51: ",<", 52: ".>", 53: "/?", 57: "  ",
	16: "qQ", 17: "wW", 18: "eE", 19: "rR", 20: "tT", 21: "yY", 22: "uU", 23: "iI", 24: "oO", 25: "pP",
	30: "aA", 31: "sS", 32: "dD", 33: "fF", 34: "gG", 35: "hH", 36: "jJ", 37: "kK", 38: "lL",
	44: "zZ", 45: "xX", 46: "cC", 47: "vV", 48: "bB", 49: "nN", 50: "mM",
}

const (
	keyRightAlt = 100
	keyMenu     = 127
)

// same are the keys that mean the same in every table: modifiers, editing
// and cursor keys, the function keys, the keypad.
var same = map[int]uint16{
	1: k(ktLatin, 27), 14: k(ktLatin, 127), 15: k(ktLatin, 9), 28: kEnter,
	29: k(ktShift, kgCtrl), 97: k(ktShift, kgCtrl), 42: k(ktShift, kgShift), 54: k(ktShift, kgShift),
	56: k(ktShift, kgAlt), keyRightAlt: k(ktShift, kgAlt), 58: kCaps, 69: kNum, 70: kHold,
	87: k(ktFn, 10), 88: k(ktFn, 11), // F11, F12
	71: k(ktPad, 7), 72: k(ktPad, 8), 73: k(ktPad, 9), 74: k(ktPad, 11), // KP7-9, KP-
	75: k(ktPad, 4), 76: k(ktPad, 5), 77: k(ktPad, 6), 78: k(ktPad, 10), // KP4-6, KP+
	79: k(ktPad, 1), 80: k(ktPad, 2), 81: k(ktPad, 3), 82: k(ktPad, 0), 83: k(ktPad, 16), // KP1-3, KP0, KP.
	55: k(ktPad, padStar), 98: k(ktPad, 13), 96: k(ktPad, 14), // KP*, KP/, KP Enter
	102: k(ktFn, 20), 110: k(ktFn, 21), 111: k(ktFn, 22), 107: k(ktFn, 23), // Home, Insert, Delete, End
	104: k(ktFn, 24), 109: k(ktFn, 25), // Page Up, Page Down
	103: k(ktCur, 3), 105: k(ktCur, 1), 106: k(ktCur, 2), 108: k(ktCur, 0), // Up, Left, Right, Down
	59: k(ktFn, 0), 60: k(ktFn, 1), 61: k(ktFn, 2), 62: k(ktFn, 3), 63: k(ktFn, 4), // F1-F5
	64: k(ktFn, 5), 65: k(ktFn, 6), 66: k(ktFn, 7), 67: k(ktFn, 8), 68: k(ktFn, 9), // F6-F10
	keyMenu: kCompose,
}

var us = makeUS()

// US is the layout a boot starts with.
func US() *Map { return us }

func makeUS() *Map {
	m := &Map{}
	for t := range m.tables {
		tab := &Table{}
		for i := range tab {
			tab[i] = Hole
		}
		for key, v := range same {
			tab[key] = v
		}
		m.tables[t] = tab
	}
	for key, s := range printable {
		typ := ktLatin
		if s[0] >= 'a' && s[0] <= 'z' {
			typ = ktLetter
		}
		m.tables[0][key], m.tables[Shift][key] = k(typ, int(s[0])), k(typ, int(s[1]))
	}
	return m
}
