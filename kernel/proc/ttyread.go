package proc

// ttyread.go - reading a terminal from the background (W29-S03, BUG-0041):
// a process outside its controlling terminal's foreground group must not
// take the foreground's input. As on Linux, SIGTTIN goes to the reader's
// group and the read answers EINTR, which restarts it once the group is
// continued (W35-S01: SIGTTIN stops at its default action, stop.go) or a
// handler with SA_RESTART returns; a reader that ignores or blocks SIGTTIN,
// or whose group is orphaned, gets EIO. Since W35-S01 a background write
// does the same with SIGTTOU when the terminal has TOSTOP, except that a
// writer ignoring or blocking SIGTTOU just writes, as Linux lets it. Until W29 a
// background process read the terminal: a test's leftover child took the
// keys a smoke typed into the shell. A terminal that is not the reader's
// controlling one is read freely, and so is the console by the process that
// took its keyboard with KDSKBMODE (BUG-0058): Linux's X server opens a VT of
// its own (VT_OPENQRY), never its controlling terminal, while Burrow's one
// console is both. A process with no controlling terminal at all (setsid,
// TIOCNOTTY) reads any terminal freely (BUG-0117: tmux's server reads the
// client's terminal, passed over a socket). Docs:
// docs/02-architecture/POSIX_COVERAGE.md.

import (
	"syscall"

	"burrow/kernel/tty"
)

// backgroundRead is what a read of term by t must answer instead of
// reading (0: read it).
func (t *Thread) backgroundRead(term *tty.TTY) int64 { return t.background(term, sigTTIN) }

// backgroundWrite is the same for a write (0: write it): only with TOSTOP.
func (t *Thread) backgroundWrite(term *tty.TTY) int64 {
	if term.Termios().Lflag&tty.TOSTOP == 0 {
		return 0
	}
	return t.background(term, sigTTOU)
}

// background is what an access of term by t answers instead of going on
// when t's group is in the background: sig (SIGTTIN or SIGTTOU) to the
// group and EINTR, or EIO (0: go on).
func (t *Thread) background(term *tty.TTY, sig int) int64 {
	p, s := t.p, t.p.sys
	p.mu.Lock()
	lost := p.lostTTY
	pgid := p.PGID
	ignored := p.actions[sig].handler == sigIGN
	blocked := t.sigMask&bit(sig) != 0
	p.mu.Unlock()
	s.mu.Lock()
	console, v := s.tty, s.vt
	s.mu.Unlock()
	if ctty := p.terminalOf(); ctty != term && lost != term {
		return 0 // BUG-0117: not its controlling terminal, so no background
	}
	if term == console && v != nil && v.KeyboardOwner() == p.PID {
		return 0 // BUG-0058: its own VT on Linux (an X server in the background)
	}
	if lost == term {
		if sig == sigTTOU {
			return 0
		}
		return -int64(syscall.EIO) // its session is over: the keys are the next login's
	}
	if fg := term.Foreground(); fg == 0 || fg == pgid {
		return 0
	}
	switch {
	case (ignored || blocked) && sig == sigTTOU:
		return 0 // Linux writes when SIGTTOU would not stop the writer
	case ignored || blocked || s.orphanedGroup(pgid):
		return -int64(syscall.EIO)
	}
	s.KillGroup(pgid, sig)
	p.mu.Lock()
	t.wakeLocked() // the access runs again whichever thread takes the signal (BUG-0283)
	p.mu.Unlock()
	return -int64(syscall.EINTR)
}

// orphanedGroup says whether no member of group pgid has a parent in
// another group of the same session (POSIX's orphaned process group).
func (s *System) orphanedGroup(pgid int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.byPID {
		if q.PGID != pgid || q.zombie {
			continue
		}
		if parent := s.byPID[q.PPID]; parent != nil && parent.PGID != pgid && parent.SID == q.SID {
			return false
		}
	}
	return true
}
