package proc

// ttyread.go - reading a terminal from the background (W29-S03, BUG-0041):
// a process outside its controlling terminal's foreground group must not
// take the foreground's input. Linux stops the reader's group with SIGTTIN;
// Burrow has no stopped processes yet (stop signals are ignored by
// default), so a reader that has a SIGTTIN handler gets the signal sent to
// its group and EINTR (restarted under SA_RESTART, as Linux's
// ERESTARTSYS), and one that would be stopped, ignores or blocks SIGTTIN,
// or whose group is orphaned gets EIO, as Linux answers those. Until W29 a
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
func (t *Thread) backgroundRead(term *tty.TTY) int64 {
	p, s := t.p, t.p.sys
	p.mu.Lock()
	ctty, none := p.ctty, p.noCtty
	pgid := p.PGID
	handled := p.actions[sigTTIN].handler != sigDFL && p.actions[sigTTIN].handler != sigIGN
	blocked := t.sigMask&bit(sigTTIN) != 0
	p.mu.Unlock()
	s.mu.Lock()
	console, v := s.tty, s.vt
	s.mu.Unlock()
	if none {
		return 0 // BUG-0117: no controlling terminal, so no background
	}
	if ctty == nil {
		ctty = console // the console is everyone's until setsid or TIOCSCTTY
	}
	if term != ctty {
		return 0
	}
	if term == console && v != nil && v.KeyboardOwner() == p.PID {
		return 0 // BUG-0058: its own VT on Linux (an X server in the background)
	}
	if fg := term.Foreground(); fg == 0 || fg == pgid {
		return 0
	}
	if !handled || blocked || s.orphanedGroup(pgid) {
		return -int64(syscall.EIO)
	}
	s.KillGroup(pgid, sigTTIN)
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
