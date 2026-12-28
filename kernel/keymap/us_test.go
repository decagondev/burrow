package keymap

import "testing"

func TestUSEntries(t *testing.T) {
	for _, c := range []struct {
		table, index int
		want         uint16
	}{
		{0, 30, 0x0b61},             // a: K(KT_LETTER,'a')
		{Shift, 30, 0x0b41},         // A
		{0, 2, 0x0031},              // 1: K(KT_LATIN,'1')
		{Shift, 2, 0x0021},          // !
		{0, 28, 0x0201},             // Enter: K_ENTER
		{0, 42, 0x0700},             // left Shift: K_SHIFT
		{0, 29, 0x0702},             // left Ctrl: K_CTRL
		{0, 56, 0x0703},             // left Alt: K_ALT
		{0, 59, 0x0100},             // F1: K(KT_FN,0)
		{0, 103, 0x0603},            // Up: K_UP
		{AltGr, 30, 0x0200},         // AltGr+a: K_HOLE
		{AltGr | Shift, 42, 0x0700}, // modifiers in every table
		{0, 0, 0x0200},              // key code 0: nothing
		{0, 57, 0x0020},             // space
		{Shift, 40, uint16('"')},    // Shift+'
		{0, 14, uint16(0x7f)},       // Backspace sends DEL
	} {
		if got := US().Entry(c.table, c.index); got != c.want {
			t.Errorf("table %d key %d = %#04x, want %#04x", c.table, c.index, got, c.want)
		}
	}
	if got := US().Entry(0, 200); got != Hole {
		t.Errorf("key code 200 = %#x", got)
	}
}
