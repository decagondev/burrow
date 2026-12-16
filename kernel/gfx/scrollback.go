package gfx

// scrollback.go - the console's history (W51-S01, E32.F02): rows that
// scroll off the top of the main screen are kept, up to a limit, and the
// view can be moved back over them and forward again (Shift+PageUp and
// Shift+PageDown, taken by the kernel's key path). Rows scrolled by a
// region that does not start at the top, or on the alternate screen
// (full-screen programs), are not kept. Never draws while the view is at
// the bottom; new output always returns the view there first.
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S01).

// DefaultScrollback is the history's size in rows without kargs scrollback=.
const DefaultScrollback = 2000

// scrollback is a ring of up to max rows of cells, oldest first.
type scrollback struct {
	rows  [][]cell
	start int // index of the oldest row in rows
	n     int // rows kept
	max   int
	back  int // rows the view is moved back from the bottom; 0: live
}

// row is the i-th oldest kept row.
func (s *scrollback) row(i int) []cell { return s.rows[(s.start+i)%len(s.rows)] }

// push keeps a copy of one row, dropping the oldest when full. Row slices
// are reused once the ring is full, so a full history allocates nothing.
func (s *scrollback) push(r []cell) {
	if s.max <= 0 {
		return
	}
	if len(s.rows) < s.max {
		s.rows = append(s.rows, append([]cell(nil), r...))
		s.n++
		return
	}
	copy(s.rows[s.start], r)
	s.start = (s.start + 1) % len(s.rows)
}

// SetScrollback sets the history's size in rows (0 turns it off) and
// forgets what was kept.
func (c *Console) SetScrollback(rows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.toBottom()
	c.sb = scrollback{max: max(rows, 0)}
}

// Scrollback is how many rows are kept and how far back the view is.
func (c *Console) Scrollback() (kept, back int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sb.n, c.sb.back
}

// keep pushes the main screen's top n rows into the history before a
// scroll of the whole screen moves them out.
func (c *Console) keep(top, n int) {
	if top != 0 || c.alt != nil || c.sb.max <= 0 {
		return
	}
	for r := 0; r < n; r++ {
		c.sb.push(c.cells[r*c.cols : (r+1)*c.cols])
	}
}

// ScrollView moves the view rows back (positive) or forward (negative),
// within the history, and redraws. A page is half the screen's rows, as
// Linux's console moves on Shift+PageUp.
func (c *Console) ScrollView(rows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cols == 0 || c.rows == 0 {
		return
	}
	back := min(max(c.sb.back+rows, 0), c.sb.n)
	if back == c.sb.back {
		return
	}
	if c.sb.back == 0 {
		c.drawCursor(false)
	}
	c.sb.back = back
	c.drawView()
	if back == 0 {
		c.drawCursor(true)
	}
	c.flush()
}

// toBottom returns a moved view to the live screen (before any output).
func (c *Console) toBottom() {
	if c.sb.back == 0 {
		return
	}
	c.sb.back = 0
	c.drawView()
}

// drawView paints every row as the view shows it: the last back rows of
// the history, then the screen's rows above its bottom.
func (c *Console) drawView() {
	for r := 0; r < c.rows; r++ {
		line := c.sb.n - c.sb.back + r
		for col := 0; col < c.cols; col++ {
			if line < c.sb.n {
				c.drawCellValue(col, r, c.sb.row(line)[col])
			} else {
				c.drawCellValue(col, r, c.cells[(line-c.sb.n)*c.cols+col])
			}
		}
	}
}
