package proc

// priority.go - getpriority(2) and setpriority(2) (W29-S03): each process
// has a nice value (-20..19, 0 at first, inherited by fork, kept by
// execve) for PRIO_PROCESS, PRIO_PGRP and PRIO_USER, with Linux's rules: a
// process of another user is EPERM without CAP_SYS_NICE, and only
// CAP_SYS_NICE may lower a nice value (EACCES). The nucleus's one run queue does
// not weigh it: it is kept and reported, as nice(1) and CPython's
// os.setpriority expect, and never makes a thread run more or less.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import "syscall"

const (
	prioProcess = 0
	prioPgrp    = 1
	prioUser    = 2
	niceMin     = -20
	niceMax     = 19
)

// prioTargets are the processes (which, who) names; nil for a bad which.
func (p *Process) prioTargets(which, who uint64) ([]*Process, int64) {
	s, id := p.sys, int(int32(who))
	match := func(q *Process) bool { return false }
	switch which {
	case prioProcess:
		if id == 0 {
			id = p.PID
		} else if id = p.in(id); id == 0 { // BUG-0318: the caller's number
			return nil, -int64(syscall.ESRCH)
		}
		match = func(q *Process) bool { return q.PID == id }
	case prioPgrp:
		if id == 0 {
			id = p.PGID
		} else if id = p.in(id); id == 0 {
			return nil, -int64(syscall.ESRCH)
		}
		match = func(q *Process) bool { return q.PGID == id }
	case prioUser:
		if id == 0 {
			id = int(p.Cred().UID[0])
		} else {
			c := p.Cred()
			uid, known := c.userNS().toKernel(uint32(id), false)
			if !known {
				return nil, -int64(syscall.ESRCH)
			}
			id = int(uid)
		}
		match = func(q *Process) bool { return int(q.Cred().UID[0]) == id }
	default:
		return nil, -int64(syscall.EINVAL)
	}
	s.mu.Lock()
	all := make([]*Process, 0, len(s.byPID))
	for _, q := range s.byPID {
		all = append(all, q)
	}
	s.mu.Unlock()
	var out []*Process
	for _, q := range all {
		if q.PID > 1 && !q.isExited() && match(q) {
			out = append(out, q)
		}
	}
	if len(out) == 0 {
		return nil, -int64(syscall.ESRCH)
	}
	return out, 0
}

func (q *Process) isExited() bool { q.mu.Lock(); defer q.mu.Unlock(); return q.exited }

// getpriority(which, who): 20 - the lowest nice value among them (1..40).
func sysGetpriorityFn(p *Process, a [6]uint64) (int64, bool) {
	ps, e := p.prioTargets(a[0], a[1])
	if e < 0 {
		return ok(e)
	}
	best := niceMax
	for _, q := range ps {
		q.mu.Lock()
		best = min(best, q.nice)
		q.mu.Unlock()
	}
	return ok(int64(20 - best))
}

// setpriority(which, who, prio): every one's nice value, clamped.
func sysSetpriorityFn(p *Process, a [6]uint64) (int64, bool) {
	ps, e := p.prioTargets(a[0], a[1])
	if e < 0 {
		return ok(e)
	}
	nice := min(max(int(int32(a[2])), niceMin), niceMax)
	c := p.Cred()
	me, mayNice := c.UID, c.capable(capSysNice)
	for _, q := range ps {
		them := q.Cred().UID
		if !mayNice && me[1] != them[0] && me[1] != them[1] {
			return ok(-int64(syscall.EPERM))
		}
		q.mu.Lock()
		lower := nice < q.nice
		q.mu.Unlock()
		if lower && !mayNice {
			return ok(-int64(syscall.EACCES))
		}
	}
	for _, q := range ps {
		q.mu.Lock()
		q.nice = nice
		q.mu.Unlock()
	}
	return ok(0)
}

func init() {
	table[140] = sysGetpriorityFn
	table[141] = sysSetpriorityFn
}
