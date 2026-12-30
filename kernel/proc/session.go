package proc

// session.go - a session and its terminal (W59-S02, BUG-0328). A process
// has a controlling terminal or none (process.go: ctty, noCtty), passed on
// by fork; the terminal knows the session it serves (kernel/tty, its
// number). A session's leader gets one with TIOCSCTTY or by opening one
// for reading without O_NOCTTY, and the session loses it when the leader
// ends or lets go of it, or when a pseudo-terminal's master closes: then
// SIGHUP goes out as on Linux (disassociate_ctty, tty_signal_session_leader).
// A stopped group that an exit leaves with nobody to continue it gets
// SIGHUP and SIGCONT (kill_orphaned_pgrp). Different from Linux: the
// console's open files still write after its session ended; only reading is
// refused (EIO). Must never: hold s.mu or p.mu while it signals. Docs:
// docs/02-architecture/POSIX_COVERAGE.md.

import (
	"syscall"

	"burrow/kernel/tty"
)

// terminalOf is p's controlling terminal, nil for none. The console is a
// process's terminal until setsid or TIOCNOTTY.
func (p *Process) terminalOf() *tty.TTY {
	p.mu.Lock()
	ctty, none := p.ctty, p.noCtty
	p.mu.Unlock()
	if ctty != nil || none {
		return ctty
	}
	p.sys.mu.Lock()
	defer p.sys.mu.Unlock()
	return p.sys.tty
}

// session is p's session and process group, and whether p leads it.
func (p *Process) session() (sid, pgid int, leader bool) {
	p.sys.mu.Lock()
	defer p.sys.mu.Unlock()
	return p.SID, p.PGID, p.SID == p.PID
}

// hasTerminal: p's session has a terminal. A program the kernel started
// beside the console's (svc) has the console's files, not the console.
func (p *Process) hasTerminal(sid int) bool {
	t := p.terminalOf()
	return t != nil && t.Session() == sid
}

// setTerminal is TIOCSCTTY: t becomes the terminal of p's session. steal
// (root's, with the argument 1) takes it from another session.
func (p *Process) setTerminal(t *tty.TTY, steal bool) int64 {
	sid, pgid, leader := p.session()
	if leader && t.Session() == sid {
		return 0
	}
	if !leader || p.hasTerminal(sid) {
		return -int64(syscall.EPERM)
	}
	c := p.Cred()
	old, taken := t.TakeSession(sid, pgid, steal && c.capable(capSysAdmin))
	if !taken {
		return -int64(syscall.EPERM)
	}
	if old != 0 {
		p.sys.forgetTerminal(t, old, false)
	}
	p.mu.Lock()
	p.ctty, p.noCtty, p.lostTTY = t, false, nil
	p.mu.Unlock()
	return 0
}

// TakeConsole gives the console to p, a program the kernel starts there
// (login, the console's run), whoever had it; LeaveConsole ends that once p
// has ended.
func (p *Process) TakeConsole() {
	sid, pgid, _ := p.session()
	p.sys.mu.Lock()
	t := p.sys.tty
	p.sys.mu.Unlock()
	if old, _ := t.TakeSession(sid, pgid, true); old != 0 && old != sid {
		p.sys.forgetTerminal(t, old, false)
	}
}

func (p *Process) LeaveConsole() {
	p.sys.mu.Lock()
	t := p.sys.tty
	p.sys.mu.Unlock()
	t.LeaveSession(p.PID)
}

// openedTerminal gives p the terminal it opened as name with flags, when a
// session's leader without one opened it to read (not the master, nor
// /dev/tty0, which is whichever console is in front).
func (p *Process) openedTerminal(f *file, name string, flags int) {
	x, slave := f.f.(ttyFile)
	if !slave || name == "dev/tty0" || flags&oNoctty != 0 || flags&oAccMode == oWRONLY {
		return
	}
	p.setTerminal(x.t, false)
}

// letGoTerminal is TIOCNOTTY, and what the end of p does to its terminal:
// a leader takes it from the whole session, and the foreground group hears.
func (p *Process) letGoTerminal(exiting bool) {
	s := p.sys
	sid, _, leader := p.session()
	t := p.terminalOf()
	if leader && t != nil {
		if fg, left := t.LeaveSession(sid); left {
			s.hangupGroup(fg, !exiting)
			s.forgetTerminal(t, sid, exiting)
		}
	}
	if !exiting {
		p.mu.Lock()
		p.ctty, p.noCtty = nil, true
		p.mu.Unlock()
	}
}

// hungUp is a pseudo-terminal's master closing: the leader of the session
// on t gets SIGHUP and SIGCONT and the session has no terminal any more.
// The foreground group's SIGHUP is the terminal's own (tty.Hangup).
func (s *System) hungUp(t *tty.TTY) {
	sid := t.Session()
	if sid == 0 {
		return
	}
	t.LeaveSession(sid)
	s.mu.Lock()
	leader := s.byPID[sid]
	s.mu.Unlock()
	if leader != nil {
		leader.send(sigHUP, sigInfo{signo: sigHUP, code: siKernel})
		leader.send(sigCONT, sigInfo{signo: sigCONT, code: siKernel})
	}
	s.forgetTerminal(t, sid, false)
}

// hangupGroup is SIGHUP for group pgid (0: none), and SIGCONT with cont.
func (s *System) hangupGroup(pgid int, cont bool) {
	if pgid == 0 {
		return
	}
	s.KillGroup(pgid, sigHUP)
	if cont {
		s.KillGroup(pgid, sigCONT)
	}
}

// forgetTerminal takes t from every process of session sid that has it.
// ended: its leader is gone, and what is left of the session may not read
// the console, which the next login reads.
func (s *System) forgetTerminal(t *tty.TTY, sid int, ended bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.byPID {
		if q.SID != sid {
			continue
		}
		q.mu.Lock()
		if q.ctty == t || q.ctty == nil && !q.noCtty && t == s.tty {
			q.ctty, q.noCtty = nil, true
			if ended && t == s.tty {
				q.lostTTY = t
			}
		}
		q.mu.Unlock()
	}
}

// leavesLocked lists the process groups that p's end may leave without
// anybody to continue them (s.mu held, before its children are given
// away): those p linked to the rest of their session as a parent, and its
// own, if its parent did that for it.
func (p *Process) leavesLocked() []int {
	var groups []int
	for _, c := range p.children {
		if c.SID == p.SID && c.PGID != p.PGID {
			groups = append(groups, c.PGID)
		}
	}
	if parent := p.sys.byPID[p.PPID]; parent != nil && parent.SID == p.SID && parent.PGID != p.PGID {
		groups = append(groups, p.PGID)
	}
	return groups
}

// hangupOrphans sends SIGHUP and SIGCONT to those of groups that are
// orphaned now and have a stopped process.
func (s *System) hangupOrphans(groups []int) {
	done := map[int]bool{}
	for _, pg := range groups {
		if !done[pg] && s.hasStopped(pg) && s.orphanedGroup(pg) {
			s.hangupGroup(pg, true)
		}
		done[pg] = true
	}
}

// hasStopped says whether a process of group pgid is stopped.
func (s *System) hasStopped(pgid int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.byPID {
		if q.PGID == pgid && !q.zombie && q.isStopped() {
			return true
		}
	}
	return false
}
