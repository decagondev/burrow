package ps2

import "testing"

func feed(d *Decoder, codes ...byte) string {
	var out []byte
	for _, c := range codes {
		out = append(out, d.Feed(c)...)
	}
	return string(out)
}

func TestDecoder(t *testing.T) {
	for _, c := range []struct {
		name  string
		codes []byte
		want  string
	}{
		{"letters and release", []byte{0x23, 0xA3, 0x17, 0x97}, "hi"},
		{"digits space enter", []byte{0x02, 0x82, 0x39, 0xB9, 0x0B, 0x8B, 0x1C, 0x9C}, "1 0\r"},
		{"left shift", []byte{0x2A, 0x23, 0xA3, 0xAA, 0x17}, "Hi"},
		{"right shift symbols", []byte{0x36, 0x02, 0x0D, 0x28, 0xB6, 0x28}, "!+\"'"},
		{"caps lock letters only", []byte{0x3A, 0xBA, 0x1E, 0x02, 0x2A, 0x1E, 0xAA, 0x3A, 0x1E}, "A1aa"},
		{"ctrl letters", []byte{0x1D, 0x2E, 0x16, 0x9D, 0x2E}, "\x03\x15c"},
		{"right ctrl via e0", []byte{0xE0, 0x1D, 0x26, 0xE0, 0x9D, 0x26}, "\x0cl"},
		{"arrows and delete", []byte{0xE0, 0x48, 0xE0, 0xC8, 0xE0, 0x4B, 0xE0, 0x53}, "\x1b[A\x1b[D\x1b[3~"},
		{"insert, page up, page down", []byte{0xE0, 0x52, 0xE0, 0x49, 0xE0, 0xC9, 0xE0, 0x51}, "\x1b[2~\x1b[5~\x1b[6~"},
		{"fake shift around print screen", []byte{0xE0, 0x2A, 0x1E, 0xE0, 0xAA}, "a"},
		{"backspace tab escape", []byte{0x0E, 0x0F, 0x01}, "\x7f\t\x1b"},
		{"unknown codes are ignored", []byte{0x3B, 0x58, 0x7F}, ""},
	} {
		var d Decoder
		if got := feed(&d, c.codes...); got != c.want {
			t.Errorf("%s: % x typed %q, want %q", c.name, c.codes, got, c.want)
		}
	}
}

// Every printable ASCII character, plus Enter, Tab and DEL, survives
// Encode then Feed.
func TestEncodeRoundTrip(t *testing.T) {
	var d Decoder
	for c := byte(0x20); c < 0x7F; c++ {
		if got := feed(&d, Encode(c)...); got != string(c) {
			t.Errorf("Encode(%q) = % x, decodes to %q", c, Encode(c), got)
		}
	}
	for _, c := range []byte{'\r', '\t', 0x7F} {
		if got := feed(&d, Encode(c)...); got != string(c) {
			t.Errorf("Encode(%q) decodes to %q", c, got)
		}
	}
	if Encode(0x01) != nil {
		t.Error("Encode(^A) should be nil: it needs ctrl")
	}
}

// The US layout types what it did before W56: every key, plain and after
// 0xE0, under every mix of Shift, Ctrl, Alt, AltGr and Caps Lock.
func TestUSAsBefore(t *testing.T) {
	mods := [][]byte{{0x2A}, {0x36}, {0x1D}, {0xE0, 0x1D}, {0x38}, {0xE0, 0x38}, {0x3A, 0xBA}}
	for mask := 0; mask < 1<<len(mods); mask++ {
		var held []byte
		for i, m := range mods {
			if mask>>i&1 != 0 {
				held = append(held, m...)
			}
		}
		for code := byte(1); code < 0x60; code++ {
			for _, prefix := range [][]byte{nil, {0xE0}} {
				keys := append(append(append([]byte{}, held...), prefix...), code)
				keys = append(append(append(keys, prefix...), code|0x80), 0x1E, 0x02)
				var now Decoder
				var before usBefore
				var want []byte
				for _, sc := range keys {
					want = append(want, before.Feed(sc)...)
				}
				if got := feed(&now, keys...); got != string(want) && !(prefix != nil && (code == 0x5D || code == 0x3A)) { // Menu is Compose; no keyboard sends e0 3a
					t.Fatalf("% x types %q, before %q", keys, got, want)
				}
			}
		}
	}
}
