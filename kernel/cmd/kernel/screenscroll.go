//go:build burrow

package main

// screenscroll.go - the screen console's history on Shift+PageUp and
// Shift+PageDown (W51-S01, E32.F02): vtKeys asks scrollView from the
// keyboard's goroutine, which must never block, so a page is only queued
// here and a goroutine of its own moves the view. Not while a program holds
// the screen (/dev/fb0, KD_GRAPHICS): the key is then the program's. kargs
// scrollback=<rows> sizes the history (0: none). Since W51-S02 kargs
// fontscale=<n> sets the console's font scale (gfx.ConsoleScale otherwise).
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S01, S02).

import (
	"os"
	"strconv"
	"strings"

	"burrow/kernel/gfx"
)

// scrollbackRows is kargs scrollback='s rows, else gfx.DefaultScrollback.
func scrollbackRows() int {
	for _, a := range os.Args[1:] {
		if v, ok := strings.CutPrefix(a, "scrollback="); ok {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				return n
			}
		}
	}
	return gfx.DefaultScrollback
}

// fontScale is kargs fontscale='s scale (1 to 8), else gfx.ConsoleScale's.
func fontScale(widthPx int) int {
	for _, a := range os.Args[1:] {
		if v, ok := strings.CutPrefix(a, "fontscale="); ok {
			if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 8 {
				return n
			}
		}
	}
	return gfx.ConsoleScale(widthPx)
}

// serveScroll starts the goroutine that moves the view, and makes
// scrollView answer.
func (s *screenOut) serveScroll() {
	s.pages = make(chan int, 8)
	go func() {
		for pages := range s.pages {
			s.mu.Lock()
			if !s.held {
				_, rows := s.con.Size()
				s.con.ScrollView(pages * max(rows/2, 1))
				s.tellCard()
			}
			s.mu.Unlock()
		}
	}()
}

// scrollView queues pages (positive: back) and says whether the console
// takes the key; never blocks.
func (s *screenOut) scrollView(pages int) bool {
	if s.pages == nil || s.heldNow.Load() {
		return false
	}
	select {
	case s.pages <- pages:
	default: // a burst of keys: the ones already queued will do
	}
	return true
}
