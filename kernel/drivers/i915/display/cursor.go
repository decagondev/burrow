package display

// cursor.go - the pointer, drawn by the chip over the picture: 64 x 64
// pixels in pages of our own. Two of them, so that a new shape is never
// seen half drawn. Haswell's only: on Gen9 the plane and the cursor share a
// store the firmware gave to the plane alone, so programs draw it there.

import (
	"burrow/kernel/drm"
)

const (
	cursorSide  = 64
	cursorPitch = cursorSide * pixelBytes
	cursorPages = cursorSide * cursorPitch / pageBytes
	cursorAlign = 4 // 16 KiB
)

type cursor struct {
	at     [2]uint32
	mem    [2]drm.Memory
	frames [2][]uint64
	shown  int // which of the two
	on     bool
}

func (c *cursor) make(mem Memory, gen Generation) error {
	if gen != Haswell {
		return nil
	}
	for i := range c.at {
		m, err := drm.NewMemory(cursorPages * pageBytes)
		if err != nil {
			return err
		}
		c.mem[i] = m
		if c.frames[i], err = m.Frames(); err != nil {
			return err
		}
		if c.at[i], err = mem.Room(cursorPages+1, cursorAlign); err != nil {
			return err
		}
		mem.Show(c.at[i], append(c.frames[i][:cursorPages:cursorPages], c.frames[i][0]))
	}
	return nil
}

// draw brings fb into the one not shown.
func (s *Screen) drawCursor(fb *drm.Framebuffer) error {
	i := 1 - s.cur.shown
	row := make([]byte, cursorPitch)
	for y := range cursorSide {
		clear(row)
		if y < fb.Height {
			if _, err := fb.Object.Mem.ReadAt(row[:min(fb.Width, cursorSide)*pixelBytes], int64(fb.Offset+y*fb.Pitch)); err != nil {
				return err
			}
		}
		if _, err := s.cur.mem[i].WriteAt(row, int64(y*cursorPitch)); err != nil {
			return err
		}
	}
	s.mem.Flush(s.cur.frames[i])
	s.cur.shown = i
	return nil
}

// showCursor puts the pointer where f has it.
func (s *Screen) showCursor(f drm.Frame) error {
	if s.gen != Haswell {
		return nil
	}
	if f.Cursor == nil || f.CursorX <= -cursorSide || f.CursorY <= -cursorSide || f.CursorX >= s.pipes[0].src[0] || f.CursorY >= s.pipes[0].src[1] {
		s.hideCursor()
		if f.Cursor == nil || !f.CursorFresh {
			return nil
		}
		return s.drawCursor(f.Cursor)
	}
	if f.CursorFresh {
		if err := s.drawCursor(f.Cursor); err != nil {
			return err
		}
	}
	for _, p := range s.pipes {
		if !s.cur.on {
			s.markCursor(p.n)
		}
		s.r.W32(ofPipe(regCursor, p.n), cursor64)
		s.r.W32(ofPipe(regCursorPos, p.n), cursorPlace(f.CursorX, cursorSignX, 0)|cursorPlace(f.CursorY, cursorSignY, 16))
		s.r.W32(ofPipe(regCursorAt, p.n), s.cur.at[s.cur.shown])
	}
	s.cur.on = true
	return nil
}

func cursorPlace(v int, sign, shift uint32) uint32 {
	if v < 0 {
		return uint32(-v)<<shift | sign
	}
	return uint32(v) << shift
}

func (s *Screen) hideCursor() {
	if !s.cur.on {
		return
	}
	s.cur.on = false
	for _, p := range s.pipes {
		s.r.W32(ofPipe(regCursor, p.n), 0)
		s.r.W32(ofPipe(regCursorAt, p.n), 0)
	}
}

// markCursor has the chip keep as much of the cursor ready as it needs; the
// firmware, which had none, may have said 0.
func (s *Screen) markCursor(n int) {
	off := uint32(regMarks + 4*n)
	if n == 2 {
		off = regMarksC
	}
	if v := s.r.R32(off); v&cursorMarkMax < cursorMark {
		s.r.W32(off, v&^cursorMarkMax|cursorMark)
	}
}
