package gfx

// utf8.go - the console's UTF-8 decoder (W51-S04, E32.F08): bytes in, one
// rune out at the end of each character. A byte that cannot continue or
// start a character gives U+FFFD, as Linux's console does, and a stray
// continuation byte is dropped into that one replacement. Pure.
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S04).

const replacement = 0xFFFD

type utf8Dec struct {
	r    rune
	need int // continuation bytes still wanted
	min  rune
}

// feed takes one byte >= 0x80, or any byte while a character is open; it
// returns the characters it completes (at most two: a broken one and the
// byte that broke it).
func (d *utf8Dec) feed(b byte, out []rune) []rune {
	if d.need > 0 {
		if b&0xC0 == 0x80 {
			d.r = d.r<<6 | rune(b&0x3F)
			if d.need--; d.need == 0 {
				r := d.r
				if r < d.min || r > 0x10FFFF || (r >= 0xD800 && r <= 0xDFFF) {
					r = replacement
				}
				out = append(out, r)
			}
			return out
		}
		d.need = 0
		out = append(out, replacement)
		if b < 0x80 {
			return append(out, rune(b))
		}
	}
	switch {
	case b < 0x80:
		return append(out, rune(b))
	case b&0xE0 == 0xC0:
		d.r, d.need, d.min = rune(b&0x1F), 1, 0x80
	case b&0xF0 == 0xE0:
		d.r, d.need, d.min = rune(b&0x0F), 2, 0x800
	case b&0xF8 == 0xF0:
		d.r, d.need, d.min = rune(b&0x07), 3, 0x10000
	default:
		return append(out, replacement)
	}
	return out
}

// open is whether a character has started and not ended.
func (d *utf8Dec) open() bool { return d.need > 0 }
