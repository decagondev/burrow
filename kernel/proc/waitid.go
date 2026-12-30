package proc

// waitid.go - waitid(2) (W15-S02: Qt's QProcess reaps its children with
// it) and the child search it shares with wait4; since BUG-0116 also
// P_PIDFD (GLib 2.90's child watch). Since W35-S01 a child's stop
// (WSTOPPED, wait4's WUNTRACED) and continue (WCONTINUED) are reported once
// each (stop.go). Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	pAll   = 0
	pPID   = 1
	pPGID  = 2
	pPIDFD = 3

	wExited    = 4
	wStopped   = 2
	wContinued = 8
	wNoWait    = 0x01000000
	// __WNOTHREAD, __WALL, __WCLONE: which children a wait sees by how they
	// were made; Burrow's waits see every one (W35-S02: gdb and strace pass __WALL)
	wKernelFlags = 0x20000000 | 0x40000000 | 0x80000000

	cldExited   = 1
	cldKilled   = 2
	cldDumped   = 3 // killed, and a core was written (W44-S05)
	siginfoSize = 128
)

// childExited wakes everyone waiting for p's children: init's reaper by
// its token, and every thread in waitChild by closing childGen. One token
// woke one of several threads waiting for different children, which went
// back to sleep, and the thread the child was for never woke (BUG-0051:
// regrtest's workers, a thread waiting for each). Called with s.mu held.
func (p *Process) childExited() {
	select {
	case p.childEvent <- struct{}{}:
	default: // already signalled
	}
	close(p.childGen)
	p.childGen = make(chan struct{})
}

// waited is what a wait found: the child and what happened to it
// (cldExited/cldKilled from its exit, cldStopped or cldContinued) with the
// signal of a stop.
type waited struct {
	c         *Process
	code, sig int
	tid       int // W35-S02: a tracee's thread (0: the process, c.PID)
	note      int // ...and its stop's status word (code cldTrapped)
	// W35-S03: a traced thread's exit (note: its wait status), never reaped
	threadExit bool
	seen       int // W39-S03: id() as the waiter names it, taken before the reap
}

// id is the pid (or a tracee's TID) a wait returns for w.
func (w waited) id() int {
	if w.tid != 0 {
		return w.tid
	}
	return w.c.PID
}

// status is wait4's status word for w.
func (w waited) status() uint64 {
	if w.threadExit {
		return uint64(w.note)
	}
	switch w.code {
	case cldTrapped:
		return uint64(w.note)
	case cldStopped:
		return uint64(w.sig&0xFF)<<8 | 0x7F
	case cldContinued:
		return 0xFFFF
	}
	return w.c.waitStatus()
}

// waitChild waits for a child that match accepts to have something want
// asks for (wExited, wStopped, wContinued) and returns it: an exited one
// reaped and a stop or continue forgotten, unless keep. -ECHILD when no
// child matches; with noHang, an empty waited and 0 when none is ready;
// -EINTR on a signal.
func (t *Thread) waitChild(match func(c *Process, id int) bool, want uint64, noHang, keep bool) (waited, int64) {
	p, s := t.p, t.p.sys
	for {
		s.mu.Lock()
		found, any := p.traceeReadyLocked(match, keep) // W35-S02: a tracee's stops are its tracer's
		for _, c := range p.children {
			if found.c != nil {
				break
			}
			if !match(c, c.PID) {
				continue
			}
			any = true
			if w, ready := c.readyFor(want); ready {
				found = w
			}
		}
		if found.c != nil {
			found.seen = p.out(found.id()) // W39-S03: before a reap gives the number back
		}
		if found.c != nil && !keep && found.tid == 0 {
			if found.code == cldStopped || found.code == cldContinued {
				found.c.waitNote = 0
			} else {
				delete(p.children, found.c.PID)
				delete(s.byPID, found.c.PID)
				found.c.pidSpace().drop(found.c.PID) // W39-S03
				p.dropTraceeLocked(found.c)
			}
		}
		exited := p.childGen // closed by the next exit, stop or continue, which this scan missed
		s.mu.Unlock()
		if afterWaitScan != nil && found.c == nil && any && !noHang {
			afterWaitScan(t) // tests: an event and its SIGCHLD between the scan and the wait
		}
		switch {
		case found.c != nil:
			if !keep && found.tid == 0 && found.code != cldStopped && found.code != cldContinued {
				p.reaped(found.c) // its CPU time joins ours (W23-S02)
			}
			return found, 0
		case !any:
			return waited{}, -int64(syscall.ECHILD)
		case noHang:
			return waited{}, 0
		}
		select {
		case <-exited:
		case <-t.cancel():
			// BUG-0258: a child's stop or exit wakes the waiter and sends the
			// SIGCHLD that interrupts it at once, and select picks either.
			// Linux looks again before it gives up, so the event is not lost
			// to an EINTR (or a restart, with SA_RESTART).
			if w, e := t.waitChild(match, want, true, keep); w.c != nil {
				return w, e
			}
			return waited{}, -int64(syscall.EINTR)
		}
	}
}

// afterWaitScan, when set (tests only), runs between waitChild's scan that
// found nothing and its wait (BUG-0258).
var afterWaitScan func(t *Thread)

// readyFor says whether c has something want asks for (s.mu held).
func (c *Process) readyFor(want uint64) (waited, bool) {
	switch {
	case c.zombie:
		if want&wExited == 0 {
			return waited{}, false
		}
		if c.termSig != 0 {
			return waited{c: c, code: c.killedCode(), sig: c.termSig}, true
		}
		return waited{c: c, code: cldExited}, true
	case c.waitNote == cldStopped && want&wStopped != 0, c.waitNote == cldContinued && want&wContinued != 0:
		return waited{c: c, code: c.waitNote, sig: c.waitSig}, true
	}
	return waited{}, false
}

// waitid(idtype, id, siginfo_t *info, options, rusage).
func sysWaitidFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	idtype, id, infoVA, options := a[0], int(int32(a[1])), a[2], a[3]
	var match func(c *Process, tid int) bool
	switch idtype {
	case pAll:
		match = func(*Process, int) bool { return true }
	case pPID:
		if id <= 0 { // BUG-0318
			return ok(-int64(syscall.EINVAL))
		}
		id = p.in(id) // W39-S03: the caller's number (0 matches nothing)
		match = func(_ *Process, tid int) bool { return id != 0 && tid == id }
	case pPGID:
		if id == 0 {
			id = p.PGID
		} else {
			id = p.in(id)
		}
		match = func(c *Process, _ int) bool { return c.PGID == id }
	case pPIDFD: // BUG-0116: the child a pidfd names
		f := p.fds.get(uint64(id))
		pf, isP := (*pidfd)(nil), false
		if f != nil {
			pf, isP = f.f.(*pidfd)
		}
		if !isP {
			return ok(-int64(syscall.EBADF))
		}
		match = func(c *Process, _ int) bool { return c == pf.target }
	default:
		return ok(-int64(syscall.EINVAL))
	}
	if options&(wExited|wStopped|wContinued) == 0 || options&^(wExited|wStopped|wContinued|wNoHang|wNoWait|wKernelFlags) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	w, e := t.waitChild(match, options&(wExited|wStopped|wContinued), options&wNoHang != 0, options&wNoWait != 0)
	if e < 0 {
		return ok(e)
	}
	if w.c != nil && w.tid == 0 && w.code != cldStopped && w.code != cldContinued {
		if err := p.childUsage(w.c, a[4]); err != nil {
			return ok(errno(err))
		}
	}
	if infoVA != 0 {
		return ok(errno(p.mem.CopyOut(infoVA, siginfo(w, p))))
	}
	return ok(0)
}

// chldInfo is the SIGCHLD that c's stop, continue or exit sends: id is its
// pid, or a traced thread's TID, and si_uid its real uid, as waitid's
// siginfo says (BUG-0122: the signal said 0).
func chldInfo(c *Process, id, code, status int32) sigInfo {
	return sigInfo{signo: sigCHLD, code: code, pid: id, status: status, uid: c.Cred().UID[idReal]}
}

// siginfo is the siginfo_t waitid fills for what it found (all zeros when
// nothing was ready: WNOHANG).
func siginfo(w waited, p *Process) []byte {
	b := make([]byte, siginfoSize)
	c := w.c
	if c == nil {
		return b
	}
	le := binary.LittleEndian
	le.PutUint32(b[0:], sigCHLD)
	code, status := uint32(w.code), uint32(w.sig)
	switch w.code {
	case cldExited:
		status = uint32(c.exitCode)
	case cldTrapped:
		status = uint32(w.note>>8) & 0xFF
	}
	le.PutUint32(b[8:], code)
	le.PutUint32(b[16:], uint32(w.seen)) // si_pid, as the waiter names it (W39-S03)
	wc := p.Cred()
	le.PutUint32(b[20:], wc.userNS().fromKernel(c.Cred().UID[idReal], false)) // si_uid (W19-S03), as the waiter names it (W41-S08)
	le.PutUint32(b[24:], status)
	return b
}

func init() { ttable[247] = sysWaitidFn }
