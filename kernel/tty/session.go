package tty

// session.go - which session a terminal serves (W59-S02): its number, 0
// for none, set with the foreground group when a session takes it and
// cleared with it when the session lets go. The rules (who may take it,
// who hears of the end) are kernel/proc's; this only keeps the two in one
// step, so that two leaders cannot both have the terminal. Docs:
// docs/02-architecture/POSIX_COVERAGE.md.

// Session is the session the terminal serves (0: none).
func (t *TTY) Session() int { t.mu.Lock(); defer t.mu.Unlock(); return t.sid }

// TakeSession gives the terminal to session sid with foreground group
// pgrp. It fails when another session has it, unless steal; old is that
// session (0: none).
func (t *TTY) TakeSession(sid, pgrp int, steal bool) (old int, taken bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if old = t.sid; old != 0 && old != sid && !steal {
		return old, false
	}
	t.sid, t.fg = sid, pgrp
	return old, true
}

// LeaveSession ends session sid's hold on the terminal and returns the
// foreground group it had; false if another session has it.
func (t *TTY) LeaveSession(sid int) (fg int, left bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sid != sid || sid == 0 {
		return 0, false
	}
	fg = t.fg
	t.sid, t.fg = 0, 0
	return fg, true
}
