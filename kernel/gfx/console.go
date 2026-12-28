package gfx

import (
	"image"
	"sync"
	"sync/atomic"
)

// Console is a text terminal in a rectangle of the framebuffer: an
// io.Writer that understands \n, \r, \b and \t, wraps long lines and
// scrolls, and (W13-S02) the VT100 subset editors and shells use (vt.go).
// It keeps a grid of cells, so it can redraw, show a cursor and swap to an
// alternate screen. The kernel tees the serial console into it. It never
// draws outside its area. BUG-0112: it draws into a copy of its area in
// memory (fb) and writes the text rows a Write changed to the screen when
// the Write ends: a scroll moved pixels by reading the screen, which is
// write-combining memory and slow to read (16 ms a line on a 1024x768 screen).
type Console struct {
	mu         sync.Mutex
	fb         *Framebuffer    // the area's pixels in memory, at (0, 0)
	screen     *Framebuffer    // the real one
	area       image.Rectangle // in screen
	dirtyLo    int             // text rows [dirtyLo, dirtyHi) wait for flush
	dirtyHi    int
	scale      int
	defFG      Color // the colours SGR 0 returns to
	defBG      Color
	cols, rows int
	col, row   int    // col == cols: wrap before the next character
	cells      []cell // rows * cols

	// VT100 state (vt.go)
	fg, bg            Color
	reverse, bold     bool
	top, bottom       int // scrolling region, rows inclusive
	cursorOn          bool
	savedCol, savedRw int
	alt               *screenCopy // the main screen while the alternate one shows
	altShown          atomic.Bool // alt != nil, read without mu (BUG-0221)
	vt                vtParser
	utf               utf8Dec      // W51-S04: characters past ASCII (utf8.go)
	reply             func([]byte) // answers to queries (vt.go's DSR); nil: none
	sb                scrollback   // rows scrolled off the top (scrollback.go, W51-S01)
}

// SetReply gives the console a way to answer a program's queries (W34-S04:
// ESC [ 5 n and 6 n, as Linux's console does). reply is called with the
// console's lock held, so it must not block or write to the console.
func (c *Console) SetReply(reply func([]byte)) {
	c.mu.Lock()
	c.reply = reply
	c.mu.Unlock()
}

type cell struct {
	ch     rune // W51-S04: a character, decoded from UTF-8
	fg, bg Color
}

type screenCopy struct {
	cells    []cell
	col, row int
}

// NewConsole clears area and starts at its top-left cell.
func NewConsole(fb *Framebuffer, area image.Rectangle, scale int, fg, bg Color) *Console {
	area = area.Intersect(fb.Bounds())
	pitch := area.Dx() * fb.Format.Bytes
	mem, err := New(make([]byte, pitch*area.Dy()), area.Dx(), area.Dy(), pitch, fb.Format)
	if err != nil {
		panic("gfx: the console's copy of its area: " + err.Error()) // fb's own format passed New
	}
	c := &Console{fb: mem, screen: fb, area: area, scale: scale, defFG: fg, defBG: bg, fg: fg, bg: bg,
		cols: area.Dx() / (CellW * scale), rows: area.Dy() / (CellH * scale), cursorOn: true,
		sb: scrollback{max: DefaultScrollback}}
	c.cells = make([]cell, c.cols*c.rows)
	c.top, c.bottom = 0, c.rows-1
	c.clearCells(0, len(c.cells))
	mem.Fill(mem.Bounds(), bg)
	fb.Fill(area, bg)
	return c
}

// dirty marks text rows [lo, hi) for the next flush.
func (c *Console) dirty(lo, hi int) {
	if c.dirtyLo >= c.dirtyHi {
		c.dirtyLo, c.dirtyHi = lo, hi
		return
	}
	c.dirtyLo, c.dirtyHi = min(c.dirtyLo, lo), max(c.dirtyHi, hi)
}

// flush writes the dirty text rows' pixels to the screen: writes only,
// whole lines of the area at a time.
func (c *Console) flush() {
	ch, b := CellH*c.scale, c.fb.Format.Bytes
	x0, w := c.area.Min.X*b, c.area.Dx()*b
	for y := c.dirtyLo * ch; y < min(c.dirtyHi*ch, c.area.Dy()); y++ {
		dst := (c.area.Min.Y+y)*c.screen.Pitch + x0
		copy(c.screen.Mem[dst:dst+w], c.fb.Mem[y*c.fb.Pitch:y*c.fb.Pitch+w])
	}
	c.dirtyLo, c.dirtyHi = 0, 0
}

// Size is the console in character cells.
func (c *Console) Size() (cols, rows int) { return c.cols, c.rows }

// OnAltScreen: a full-screen program shows the alternate screen (?1049h).
// It takes no lock, so a writer of the same text may ask it (BUG-0221).
func (c *Console) OnAltScreen() bool { return c.altShown.Load() }

// Cursor is the cell the next character goes to.
func (c *Console) Cursor() (col, row int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.col, c.row
}

func (c *Console) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cols == 0 || c.rows == 0 {
		return len(p), nil
	}
	c.toBottom() // output shows the live screen, as on Linux's console
	c.drawCursor(false)
	for _, b := range p {
		c.put(b)
	}
	c.drawCursor(true)
	c.flush()
	return len(p), nil
}

func (c *Console) put(b byte) {
	if c.vt.state != vtGround {
		c.escape(b)
		return
	}
	if b >= 0x80 || c.utf.open() { // W51-S04: UTF-8, one cell a character
		var buf [2]rune
		for _, r := range c.utf.feed(b, buf[:0]) {
			if r >= 0x80 {
				c.putChar(r)
			} else {
				c.put(byte(r))
			}
		}
		return
	}
	switch b {
	case 0x1B:
		c.vt.start()
	case '\n':
		c.col = 0
		c.lineFeed()
	case '\r':
		c.col = 0
	case '\b':
		c.col = min(c.col, c.cols-1)
		if c.col > 0 {
			c.col--
		}
	case '\t':
		for c.putChar(' '); c.col%8 != 0 && c.col < c.cols; {
			c.putChar(' ')
		}
	default:
		if b >= 0x20 && b != 0x7F {
			c.putChar(rune(b))
		}
	}
}

func (c *Console) putChar(b rune) {
	if c.col == c.cols {
		c.col = 0
		c.lineFeed()
	}
	fg, bg := c.colours()
	c.cells[c.row*c.cols+c.col] = cell{b, fg, bg}
	c.drawCell(c.col, c.row)
	c.col++
}

// colours are what the next character is drawn in (bold and reverse applied).
func (c *Console) colours() (Color, Color) {
	fg, bg := c.fg, c.bg
	if c.bold {
		fg = brighter(fg)
	}
	if c.reverse {
		fg, bg = bg, fg
	}
	return fg, bg
}

// lineFeed moves down a row, scrolling the region at its bottom.
func (c *Console) lineFeed() {
	switch {
	case c.row == c.bottom:
		c.keep(c.top, 1) // a line scrolled off the top goes to the history
		c.scrollUp(c.top, c.bottom, 1)
	case c.row < c.rows-1:
		c.row++
	}
}

func (c *Console) drawCell(col, row int) { c.drawCellValue(col, row, c.cells[row*c.cols+col]) }

// drawCellValue draws cl at a cell of the area (the screen's or the history's).
func (c *Console) drawCellValue(col, row int, cl cell) {
	cw, ch := CellW*c.scale, CellH*c.scale
	if g := picture(cl.ch); g != nil { // W56-S02: letters past ASCII, too
		c.fb.drawBitmap(col*cw, row*ch, g, cl.fg, int64(cl.bg), c.scale)
	} else { // W51-S04: lines, blocks and dots from the cell, else a box
		c.fb.drawCellChar(col*cw, row*ch, cw, ch, c.scale, cl.ch, cl.fg, cl.bg)
	}
	c.dirty(row, row+1)
}

// drawCursor draws (or, on = false, removes) the line under the cursor's
// cell, in the cell's bottom pixel rows that no glyph inks.
func (c *Console) drawCursor(on bool) {
	col := min(c.col, c.cols-1)
	cl := c.cells[c.row*c.cols+col]
	colour := cl.bg
	if on && c.cursorOn {
		colour = cl.fg
	} else if cl.ch >= 0x80 { // drawn to the cell's edge: draw it again, whole
		c.drawCellValue(col, c.row, cl)
		return
	}
	cw, ch := CellW*c.scale, CellH*c.scale
	x, y := col*cw, (c.row+1)*ch-c.scale
	c.fb.Fill(image.Rect(x, y, x+cw, y+c.scale), colour)
	c.dirty(c.row, c.row+1)
}

// clearCells blanks cells [from, to) in the current background (not drawn).
func (c *Console) clearCells(from, to int) {
	for i := from; i < to; i++ {
		c.cells[i] = cell{' ', c.fg, c.bg}
	}
}

// erase blanks cells [from, to) and draws them.
func (c *Console) erase(from, to int) {
	from, to = max(from, 0), min(to, len(c.cells))
	if from >= to {
		return
	}
	c.clearCells(from, to)
	cw, ch := CellW*c.scale, CellH*c.scale
	for i := from; i < to; {
		row, col := i/c.cols, i%c.cols
		end := min(to, (row+1)*c.cols) // one span per row
		y := row * ch
		c.fb.Fill(image.Rect(col*cw, y, (end-row*c.cols)*cw, y+ch), c.bg)
		c.dirty(row, row+1)
		i = end
	}
}

// scrollUp moves rows top+n..bottom up n rows and blanks the n below.
func (c *Console) scrollUp(top, bottom, n int) {
	n = min(n, bottom-top+1)
	copy(c.cells[top*c.cols:], c.cells[(top+n)*c.cols:(bottom+1)*c.cols])
	c.moveRows(top+n, top, bottom-top+1-n)
	c.erase((bottom+1-n)*c.cols, (bottom+1)*c.cols)
}

// scrollDown moves rows top..bottom-n down n rows and blanks the n above.
func (c *Console) scrollDown(top, bottom, n int) {
	n = min(n, bottom-top+1)
	copy(c.cells[(top+n)*c.cols:(bottom+1)*c.cols], c.cells[top*c.cols:(bottom+1-n)*c.cols])
	c.moveRows(top, top+n, bottom-top+1-n)
	c.erase(top*c.cols, (top+n)*c.cols)
}

// moveRows copies count text rows of pixels from row from to row to.
func (c *Console) moveRows(from, to, count int) {
	if count <= 0 {
		return
	}
	ch, fb := CellH*c.scale, c.fb
	// the copy in memory is one block of whole lines: copy moves them as
	// memmove does, safely in either direction
	copy(fb.Mem[to*ch*fb.Pitch:(to+count)*ch*fb.Pitch], fb.Mem[from*ch*fb.Pitch:(from+count)*ch*fb.Pitch])
	c.dirty(to, to+count)
}

// redraw paints every cell (after the alternate screen swaps).
func (c *Console) redraw() {
	for r := 0; r < c.rows; r++ {
		for col := 0; col < c.cols; col++ {
			c.drawCell(col, r)
		}
	}
}
