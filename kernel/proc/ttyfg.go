package proc

// ttyfg.go - W41-S10, BUG-0144: a terminal's foreground group is changed
// only by a process whose controlling terminal it is, to a group of the
// caller's session (Linux's tiocspgrp: ENOTTY, else EPERM), and /dev/tty
// is ENXIO for a process with none. catatonit, podman's --init, has no
// terminal (conmon called setsid) and opened /dev/tty: it got the console
// and made its container the console's foreground group, so the login
// shell on the console read in the background and ended. Never changes
// which terminal a process has. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"syscall"

	"burrow/kernel/tty"
)

// cttyNone says whether p has no controlling terminal at all (setsid,
// TIOCNOTTY; BUG-0117).
func (p *Process) cttyNone() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.noCtty
}

// mayForeground is 0 when p may make pg t's foreground group, else -errno.
func (p *Process) mayForeground(t *tty.TTY, pg int) int64 {
	s := p.sys
	p.mu.Lock()
	ctty, none := p.ctty, p.noCtty
	p.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctty == nil && !none {
		ctty = s.tty // the console is a process's terminal until setsid
	}
	if none || ctty != t {
		return -int64(syscall.ENOTTY)
	}
	if pg <= 0 {
		return -int64(syscall.EINVAL)
	}
	if !s.groupInLocked(pg, p.SID) {
		return -int64(syscall.EPERM)
	}
	return 0
}

// groupInLocked says whether session sid has a process group pg (s.mu held).
func (s *System) groupInLocked(pg, sid int) bool {
	for _, q := range s.byPID {
		if q.PGID == pg && q.SID == sid {
			return true
		}
	}
	return false
}
