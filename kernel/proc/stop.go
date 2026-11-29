package proc

// stop.go - stopped processes (W35-S01): SIGSTOP, SIGTSTP, SIGTTIN and
// SIGTTOU at their default action stop every thread of a process (a group
// stop), SIGCONT continues it. A stop is a state of kernel/proc, not of the
// nucleus: a thread that reaches the point where it would go back to ring 3
// (the end of a call, an interrupt stop) while its process is stopped hands
// its saved registers to a goroutine that waits for SIGCONT or the end of
// the process, and the nucleus thread waits for an answer nobody sends yet.
// The dispatcher never waits there (quick.go declines a stopped process; a
// stop found on the dispatcher goes to a goroutine). The other threads are
// stopped through the nucleus's interrupt; one in a blocking call stops
// when its call ends. A call a stop interrupted runs again after SIGCONT,
// as Linux restarts it when no handler ran (ERESTARTSYS). The parent hears
// of a stop and a continue through wait4/waitid (WUNTRACED, WCONTINUED) and
// SIGCHLD (CLD_STOPPED, CLD_CONTINUED) unless it set SA_NOCLDSTOP. Must
// never: hold a lock while it waits, or let a stopped process escape
// SIGKILL. Docs: docs/04-plan/waves/WAVE-35-debugging.md (S01),
// POSIX_COVERAGE.md (Signals).

const (
	saNocldstop = 1 // sigaction flag: no SIGCHLD when a child stops or continues
	saNocldwait = 2 // sigaction flag: children are reaped at once (BUG-0136)

	cldStopped   = 5 // si_code of SIGCHLD and waitid's siginfo
	cldContinued = 6

	stopSignals = 1<<(sigSTOP-1) | 1<<(sigTSTP-1) | 1<<(sigTTIN-1) | 1<<(sigTTOU-1)
)

// stopSignal: sig stops a process at its default action.
func stopSignal(sig int) bool { return sig >= 1 && sig <= nSig && stopSignals&bit(sig) != 0 }

// stopsAtDefault: delivering sig with act stops the process.
func stopsAtDefault(sig int, act sigaction) bool { return act.handler == sigDFL && stopSignal(sig) }

// jobControlLocked is what sending sig does to a stop at once, before it is
// pending (p.mu held): SIGCONT continues the process and drops its pending
// stop signals; a stop signal drops a pending SIGCONT; SIGKILL wakes a
// stopped process so that it can die. It says whether p was continued (the
// parent is told once p.mu is released).
func (p *Process) jobControlLocked(sig int) bool {
	switch {
	case sig == sigCONT:
		p.dropPendingLocked(stopSignals)
		return p.wakeLocked()
	case stopSignal(sig):
		p.dropPendingLocked(bit(sigCONT))
	case sig == sigKILL:
		p.wakeLocked()       // silently: it is about to end
		p.killTracedLocked() // ...and so is a thread held for its tracer (W35-S02)
	}
	return false
}

// dropPendingLocked forgets the signals in set, the process's and every
// thread's (p.mu held).
func (p *Process) dropPendingLocked(set uint64) {
	p.pending &^= set
	for _, t := range p.threads {
		t.pending &^= set
	}
}

// wakeLocked ends a group stop (p.mu held); false if p was not stopped.
func (p *Process) wakeLocked() bool {
	if !p.stopped {
		return false
	}
	p.stopped = false
	close(p.contCh)
	return true
}

// isStopped: p is in a group stop.
func (p *Process) isStopped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopped
}

// groupStop stops p for sig: every other thread is interrupted, so it
// stops at its next return to ring 3, and the parent is told.
func (p *Process) groupStop(sig int) {
	p.mu.Lock()
	if p.stopped || p.exited {
		p.mu.Unlock()
		return
	}
	p.stopped, p.contCh, p.stopSig = true, make(chan struct{}), sig
	var others []uint64
	for _, t := range p.threads {
		if !t.exited {
			others = append(others, t.nt)
		}
	}
	p.mu.Unlock()
	for _, nt := range others {
		p.sys.nu.Interrupt(nt) // the thread that took sig is held already: a spare stop is answered at once
	}
	p.notifyParent(cldStopped, sig)
}

// waitContinue blocks while p is stopped; false once p has ended.
func (p *Process) waitContinue() bool {
	for {
		p.mu.Lock()
		stopped, ch, gone := p.stopped, p.contCh, p.exited
		p.mu.Unlock()
		switch {
		case gone:
			return false
		case !stopped:
			return true
		}
		select {
		case <-ch:
		case <-p.done:
			return false
		}
	}
}

// holdStopped takes over a thread that would return to ring 3 with
// registers r while p is stopped: it says whether it did (the caller must
// then send no answer).
func (t *Thread) holdStopped(r Regs) bool {
	if !t.p.isStopped() || t.tracerLetGo() { // W35-S03: its tracer let it run
		return false
	}
	go t.afterStop(r)
	return true
}

// afterStop waits for SIGCONT, then lets the thread go on from r: a signal
// pending by then runs first, as at the end of a call.
func (t *Thread) afterStop(r Regs) {
	p := t.p
	if t.traced() { // W35-S03: its tracer sees the group stop (ptraceevent.go)
		t.groupTraceStop(r)
		return
	}
	for {
		if !p.waitContinue() {
			return // ended while stopped: the nucleus thread is gone
		}
		sig, act, info := t.takeSignal()
		if sig != 0 {
			if !t.signal(sig, act, info, &r, -1) {
				return // ended, stopped again or held for a tracer: someone else has it
			}
		} else {
			t.resume(&r)
		}
		if !p.isStopped() {
			p.sys.nu.Reply(t.nt, int64(r.RAX))
			return
		}
	}
}

// notifyParent tells p's parent that p stopped or continued (code
// cldStopped or cldContinued, sig the signal): a wait that asked for it
// returns it once, and SIGCHLD comes unless the parent set SA_NOCLDSTOP.
func (p *Process) notifyParent(code, sig int) {
	s := p.sys
	s.mu.Lock()
	parent := s.byPID[p.PPID]
	if parent != nil {
		p.waitNote, p.waitSig = code, sig
		parent.childExited() // its waiters look again
	}
	s.mu.Unlock()
	if parent == nil {
		return
	}
	parent.mu.Lock()
	quiet := parent.actions[sigCHLD].flags&saNocldstop != 0
	parent.mu.Unlock()
	if !quiet {
		parent.send(sigCHLD, chldInfo(p, int32(parent.out(p.PID)), int32(code), int32(sig)))
	}
}

// reapsAtOnce says whether p's children are reaped as they exit (BUG-0136):
// it ignores SIGCHLD, or set SA_NOCLDWAIT for it.
func (p *Process) reapsAtOnce() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.actions[sigCHLD]
	return a.handler == sigIGN || a.flags&saNocldwait != 0
}
