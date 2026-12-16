package gfx

// utf8_test.go - the console's UTF-8 (W51-S04): characters decoded to one
// cell each, broken sequences as U+FFFD, escapes unharmed, box characters
// drawn from the cell.

import (
	"image"
	"testing"
)

func TestUTF8Decoder(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []rune
	}{
		{"a", []rune{'a'}},
		{"é", []rune{'é'}},
		{"─│┌", []rune{'─', '│', '┌'}},
		{"⣿", []rune{'⣿'}},
		{"😀", []rune{'😀'}},
		{"\xe2\x94x", []rune{replacement, 'x'}}, // cut short by ASCII
		{"\x80", []rune{replacement}},           // a stray continuation
		{"\xc0\x80", []rune{replacement}},       // overlong
		{"\xed\xa0\x80", []rune{replacement}},   // a surrogate
	} {
		var d utf8Dec
		var got []rune
		for i := 0; i < len(c.in); i++ {
			got = d.feed(c.in[i], got)
		}
		if string(got) != string(c.want) {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}

func TestConsoleUTF8OneCellEach(t *testing.T) {
	c, _ := term(t, 20, 3)
	c.Write([]byte("┌──┐é\x1b[1mb\x1b[0m\n└\xe2\x94\x80┘"))
	got := lines(c)
	if got[0] != "┌──┐éb" || got[1] != "└─┘" {
		t.Fatalf("%q", got)
	}
}

func TestBoxDrawnFromCell(t *testing.T) {
	c, fb := term(t, 4, 1)
	c.Write([]byte("\x1b[?25l─│┼█"))
	cx, cy := CellW/2, CellH/2
	// ─ meets both edges at the middle row; │ both at the middle column
	for _, p := range []image.Point{{0, cy}, {CellW - 1, cy}, {CellW + cx, 0}, {CellW + cx, CellH - 1},
		{2 * CellW, cy}, {3*CellW - 1, cy}, {2*CellW + cx, 0}, {2*CellW + cx, CellH - 1}} {
		if fb.At(p.X, p.Y) != testFG {
			t.Errorf("(%d,%d) not inked", p.X, p.Y)
		}
	}
	if fb.At(0, 0) != testBG || fb.At(CellW, cy) != testBG {
		t.Errorf("─ or │ inked off its line")
	}
	for y := 0; y < CellH; y++ { // █ is the whole cell
		for x := 3 * CellW; x < 4*CellW; x++ {
			if fb.At(x, y) != testFG {
				t.Fatalf("█ not whole at (%d,%d)", x, y)
			}
		}
	}
}

func TestBrailleAndOthers(t *testing.T) {
	c, fb := term(t, 3, 1)
	c.Write([]byte("\x1b[?25l⠁⢀中"))
	inked := func(x0 int) int {
		n := 0
		for y := 0; y < CellH; y++ {
			for x := x0; x < x0+CellW; x++ {
				if fb.At(x, y) == testFG {
					n++
				}
			}
		}
		return n
	}
	// dot 1 is top-left, dot 8 bottom-right
	if fb.At(CellW/4, CellH/8) != testFG || fb.At(CellW+3*CellW/4, 7*CellH/8) != testFG {
		t.Errorf("braille dots misplaced")
	}
	if inked(2*CellW) == 0 || inked(2*CellW) > CellW*CellH/2 {
		t.Errorf("中 is not one box: %d pixels", inked(2*CellW))
	}
}
