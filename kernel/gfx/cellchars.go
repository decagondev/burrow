package gfx

// cellchars.go - the characters the console draws from the cell instead of
// from font data (W51-S04, E32.F08): Unicode's box drawing (U+2500-257F) as
// light, heavy and double lines from the cell's middle to its edges, block
// elements (U+2580-259F) as filled parts of the cell, and braille
// (U+2800-28FF) as dots, so btop's boxes and graphs, tmux's and nvim's
// borders join from cell to cell at any scale. Any other character
// letters.go has no picture of is one hollow box. Pure: it only draws into a Framebuffer.
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S04).

import "image"

// boxArms: for U+2500 + i, the left, right, up and down arms, each 0 (none),
// 1 (light), 2 (heavy) or 3 (double). Dashed lines are drawn solid, and
// rounded corners as square ones; the diagonals are drawn apart.
var boxArms = [128]string{
	"1100", "2200", "0011", "0022", "1100", "2200", "0011", "0022", "1100", "2200", "0011", "0022",
	"0101", "0201", "0102", "0202", "1001", "2001", "1002", "2002",
	"0110", "0210", "0120", "0220", "1010", "2010", "1020", "2020",
	"0111", "0211", "0121", "0112", "0122", "0221", "0212", "0222",
	"1011", "2011", "1021", "1012", "1022", "2021", "2012", "2022",
	"1101", "2101", "1201", "2201", "1102", "2102", "1202", "2202",
	"1110", "2110", "1210", "2210", "1120", "2120", "1220", "2220",
	"1111", "2111", "1211", "2211", "1121", "1112", "1122", "2121", "1221", "2112", "1212", "2221", "2212", "2122", "1222", "2222",
	"1100", "2200", "0011", "0022",
	"3300", "0033", "0301", "0103", "0303", "3001", "1003", "3003",
	"0310", "0130", "0330", "3010", "1030", "3030",
	"0311", "0133", "0333", "3011", "1033", "3033",
	"3301", "1103", "3303", "3310", "1130", "3330", "3311", "1133", "3333",
	"0101", "1001", "1010", "0110", "", "", "",
	"1000", "0010", "0100", "0001", "2000", "0020", "0200", "0002", "1200", "0012", "2100", "0021",
}

// DrawsFromCell is whether r is drawn by drawCellChar (else by the font or
// as a box).
func DrawsFromCell(r rune) bool {
	return r >= 0x2500 && r <= 0x259F || r >= 0x2800 && r <= 0x28FF
}

// drawCellChar draws r in the w x h cell at (x, y) on its background bg.
func (f *Framebuffer) drawCellChar(x, y, w, h, scale int, r rune, fg, bg Color) {
	f.Fill(image.Rect(x, y, x+w, y+h), bg)
	cell := image.Rect(x, y, x+w, y+h)
	switch {
	case r >= 0x2571 && r <= 0x2573:
		f.diagonals(cell, scale, r, fg)
	case r >= 0x2500 && r <= 0x257F:
		f.arms(cell, scale, boxArms[r-0x2500], fg)
	case r >= 0x2580 && r <= 0x259F:
		f.block(cell, r, fg, bg)
	case r >= 0x2800 && r <= 0x28FF:
		f.braille(cell, scale, byte(r-0x2800), fg)
	default:
		t := max(1, scale)
		in := cell.Inset(t)
		in.Max.Y -= t // the cursor's rows stay clear
		f.Fill(image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+t), fg)
		f.Fill(image.Rect(in.Min.X, in.Max.Y-t, in.Max.X, in.Max.Y), fg)
		f.Fill(image.Rect(in.Min.X, in.Min.Y, in.Min.X+t, in.Max.Y), fg)
		f.Fill(image.Rect(in.Max.X-t, in.Min.Y, in.Max.X, in.Max.Y), fg)
	}
}

// arms draws each arm from the cell's middle to its edge.
func (f *Framebuffer) arms(c image.Rectangle, scale int, arms string, fg Color) {
	if len(arms) != 4 {
		return
	}
	light := max(1, scale)
	cx, cy := (c.Min.X+c.Max.X)/2, (c.Min.Y+c.Max.Y)/2
	reach := 2 * light // past the middle, so arms of any weight join
	for i := 0; i < 4; i++ {
		kind := arms[i] - '0'
		if kind == 0 {
			continue
		}
		var offs []int // where each line's centre sits across the arm
		width := light
		switch kind {
		case 2:
			offs, width = []int{0}, 2*light
		case 3:
			offs = []int{-light, light}
		default:
			offs = []int{0}
		}
		for _, o := range offs {
			var r image.Rectangle
			switch i {
			case 0: // left
				r = image.Rect(c.Min.X, cy+o-width/2, cx+reach, cy+o-width/2+width)
			case 1: // right
				r = image.Rect(cx-reach, cy+o-width/2, c.Max.X, cy+o-width/2+width)
			case 2: // up
				r = image.Rect(cx+o-width/2, c.Min.Y, cx+o-width/2+width, cy+reach)
			case 3: // down
				r = image.Rect(cx+o-width/2, cy-reach, cx+o-width/2+width, c.Max.Y)
			}
			f.Fill(r.Intersect(c), fg)
		}
	}
}

// diagonals draws U+2571 (/), U+2572 (\) or both (U+2573).
func (f *Framebuffer) diagonals(c image.Rectangle, scale int, r rune, fg Color) {
	w, h, t := c.Dx(), c.Dy(), max(1, scale)
	for y := 0; y < h; y++ {
		x := y * w / h
		if r != 0x2572 { // a rising line: bottom-left to top-right
			f.Fill(image.Rect(c.Max.X-x-t, c.Min.Y+y, c.Max.X-x, c.Min.Y+y+1).Intersect(c), fg)
		}
		if r != 0x2571 {
			f.Fill(image.Rect(c.Min.X+x, c.Min.Y+y, c.Min.X+x+t, c.Min.Y+y+1).Intersect(c), fg)
		}
	}
}

// block draws a block element: eighths, halves, quadrants and shades.
func (f *Framebuffer) block(c image.Rectangle, r rune, fg, bg Color) {
	w, h := c.Dx(), c.Dy()
	x0, y0 := c.Min.X, c.Min.Y
	fill := func(x1, y1, x2, y2 int) { f.Fill(image.Rect(x0+x1, y0+y1, x0+x2, y0+y2), fg) }
	quad := func(ul, ur, ll, lr bool) {
		if ul {
			fill(0, 0, w/2, h/2)
		}
		if ur {
			fill(w/2, 0, w, h/2)
		}
		if ll {
			fill(0, h/2, w/2, h)
		}
		if lr {
			fill(w/2, h/2, w, h)
		}
	}
	switch {
	case r == 0x2580:
		fill(0, 0, w, h/2)
	case r >= 0x2581 && r <= 0x2588: // lower eighths, then full
		n := int(r - 0x2580)
		fill(0, h-h*n/8, w, h)
	case r >= 0x2589 && r <= 0x258F: // left seven eighths down to one
		n := int(0x2590 - r)
		fill(0, 0, w*n/8, h)
	case r == 0x2590:
		fill(w/2, 0, w, h)
	case r >= 0x2591 && r <= 0x2593: // shades: a quarter, half, three quarters of fg
		f.Fill(c, mix(fg, bg, int(r-0x2590)))
	case r == 0x2594:
		fill(0, 0, w, max(1, h/8))
	case r == 0x2595:
		fill(w-max(1, w/8), 0, w, h)
	default: // the quadrants, U+2596-259F
		q := [...][4]bool{
			{false, false, true, false}, {false, false, false, true}, {true, false, false, false},
			{true, false, true, true}, {true, false, false, true}, {true, true, true, false},
			{true, true, false, true}, {false, true, false, false}, {false, true, true, false},
			{false, true, true, true},
		}[r-0x2596]
		quad(q[0], q[1], q[2], q[3])
	}
}

// mix is fg over bg at quarters/4.
func mix(fg, bg Color, quarters int) Color {
	fr, fgr, fb := fg.RGB()
	br, bgr, bb := bg.RGB()
	m := func(a, b uint8) uint8 { return uint8((int(a)*quarters + int(b)*(4-quarters)) / 4) }
	return RGB(m(fr, br), m(fgr, bgr), m(fb, bb))
}

// braille draws the dots of U+2800 + bits: dots 1-3 and 7 down the left
// column, 4-6 and 8 down the right.
func (f *Framebuffer) braille(c image.Rectangle, scale int, bits byte, fg Color) {
	w, h := c.Dx(), c.Dy()
	d := max(1, min(w/4, h/8, 2*scale))
	at := [8][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}}
	for i, p := range at {
		if bits&(1<<i) == 0 {
			continue
		}
		x := c.Min.X + w*(2*p[0]+1)/4 - d/2
		y := c.Min.Y + h*(2*p[1]+1)/8 - d/2
		f.Fill(image.Rect(x, y, x+d, y+d), fg)
	}
}
