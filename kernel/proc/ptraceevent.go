package proc

// ptraceevent.go - ptrace's events (W35-S03): with PTRACE_O_TRACEFORK,
// TRACEVFORK or TRACECLONE a traced thread's new child or thread is traced
// by the same tracer with the same options from its first instruction (it
// starts held, RegsStartHeld, and its first stop is a SIGSTOP, or
// PTRACE_EVENT_STOP when seized) and the parent stops with
// PTRACE_EVENT_FORK, VFORK or CLONE (GETEVENTMSG: the new id); TRACEEXEC
// stops an execve with PTRACE_EVENT_EXEC (the old TID) in place of the
// legacy SIGTRAP; TRACEEXIT stops exit and exit_group with
// PTRACE_EVENT_EXIT (the wait status); a traced thread that exits alone is
// reported to its tracer. And group stops while traced: a traced thread in
// a group stop is a ptrace stop its tracer sees (with PTRACE_EVENT_STOP when
// seized); CONT lets it run, PTRACE_LISTEN leaves it stopped until
// SIGCONT. Must never: let a followed child run before its tracer knows it,
// or report one group stop twice. Docs: WAVE-35-debugging.md (S03),
// PIT-146, PIT-147.

// PTRACE_EVENT_* (the matching PTRACE_O_TRACE* option is 1<<event).
const (
	eventFork      = 1
	eventVfork     = 2
	eventClone     = 3
	eventExec      = 4
	eventVforkDone = 5
	eventExit      = 6

	cloneUntraced = 0x00800000

	exitedAlone = 1 << 20 // in Thread.traceExit: its own exit(2), not its process's
)

// follow is how a new child or thread of a traced thread is traced.
type follow struct {
	tracer  *Process
	cred    Cred // the tracer's when it attached (BUG-0255)
	seized  bool
	options uint64
	event   int
}

// cloneEvent is the event a clone with flags is (Linux's rule).
func cloneEvent(flags uint64) int {
	switch {
	case flags&cloneUntraced != 0:
		return 0
	case flags&cloneVfork != 0:
		return eventVfork
	case flags&exitSignal != sigCHLD:
		return eventClone
	}
	return eventFork
}

// followFor is how t's new child or thread is traced for event (nil: it
// is not).
func (t *Thread) followFor(event int) *follow {
	s := t.p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.tracer == nil || event == 0 || t.options&(1<<event) == 0 {
		return nil
	}
	return &follow{tracer: t.tracer, cred: t.tracerCred, seized: t.seized, options: t.options, event: event}
}

// attachLocked makes c, a new thread started held, a tracee of f's tracer
// whose first stop comes before its first instruction (s.mu held).
func (f *follow) attachLocked(c *Thread) {
	if f.tracer.exited {
		return // its first stop is answered at once
	}
	c.tracer, c.tracerCred, c.seized, c.options = f.tracer, f.cred, f.seized, f.options
	if f.tracer.tracees == nil {
		f.tracer.tracees = map[int]*Thread{}
	}
	f.tracer.tracees[c.TID] = c
	c.p.mu.Lock()
	c.p.traced++
	if f.seized {
		c.interruptAsked = true
	} else {
		c.pending |= bit(sigSTOP)
		c.info[sigSTOP] = sigInfo{signo: sigSTOP, code: siKernel}
	}
	c.p.mu.Unlock()
}

// forkEvent stops t, which made child or thread id, for f's event.
func (t *Thread) forkEvent(f *follow, id int, nr uint64) {
	msg, rax := uint64(id), uint64(t.p.out(id)) // W39-S03: the answer as the caller names the child
	if tr := t.tracer; tr != nil {
		msg = uint64(tr.out(id)) // and the message as the tracer does
	}
	t.ptraceEvent(f.event, msg, int64(nr), rax)
}

// vforkDoneEvent is PTRACE_EVENT_VFORK_DONE after a vfork, once the child
// has execed or exited and its parent runs again (BUG-0162), when asked.
func (t *Thread) vforkDoneEvent(f *follow, id int, nr uint64) {
	if f.event != eventVfork || f.options&(1<<eventVforkDone) == 0 || t.tracer == nil {
		return
	}
	msg, rax := uint64(id), uint64(t.p.out(id))
	if tr := t.tracer; tr != nil {
		msg = uint64(tr.out(id))
	}
	t.ptraceEvent(eventVforkDone, msg, int64(nr), rax)
}

// ptraceEvent is a PTRACE_EVENT stop of t in call nr with message msg and
// RAX rax; false once the process has ended.
func (t *Thread) ptraceEvent(event int, msg uint64, nr int64, rax uint64) bool {
	s := t.p.sys
	var r Regs
	if s.nu.Regs(t.nt, &r, false) != nil {
		return false
	}
	t.p.mu.Lock()
	t.eventMsg = msg
	t.p.mu.Unlock()
	r.RAX = rax
	if _, alive := t.stopForTracer(&r, nr, sigTRAP, event, tstopEvent, sigInfo{signo: sigTRAP, code: int32(sigTRAP | event<<8)}); !alive {
		return false
	}
	t.resume(&r)
	return true
}

// execEvent follows a traced execve that succeeded (oldTID: the caller's
// TID before it): PTRACE_EVENT_EXEC, or the legacy SIGTRAP when not seized.
func (t *Thread) execEvent(oldTID int) {
	s := t.p.sys
	s.mu.Lock()
	tracer, options, seized := t.tracer, t.options, t.seized
	if tracer != nil && oldTID != t.TID && tracer.tracees[oldTID] == t {
		delete(tracer.tracees, oldTID) // it has the leader's id now
		tracer.tracees[t.TID] = t
	}
	s.mu.Unlock()
	switch {
	case tracer == nil:
	case options&(1<<eventExec) != 0:
		t.ptraceEvent(eventExec, uint64(tracer.out(oldTID)), sysExecve, 0)
	case !seized:
		t.send(sigTRAP, sigInfo{signo: sigTRAP, code: siUser})
	}
}

// exitEvent is PTRACE_EVENT_EXIT before t's exit or exit_group (status:
// the wait status it will have).
func (t *Thread) exitEvent(status int, nr int64) {
	if f := t.followFor(eventExit); f != nil {
		t.ptraceEvent(eventExit, uint64(status), nr, 0)
	}
}

// threadGone tells t's tracer that t, not its process, exited with code.
func (t *Thread) threadGone(code int) {
	s := t.p.sys
	s.mu.Lock()
	tracer := t.tracer
	if tracer != nil {
		t.traceGone, t.traceExit, t.traceNote = true, code<<8|exitedAlone, 0
		tracer.childExited()
	}
	s.mu.Unlock()
	if tracer == nil {
		return
	}
	t.p.mu.Lock()
	t.p.traced--
	t.p.mu.Unlock()
	tracer.send(sigCHLD, chldInfo(t.p, int32(tracer.out(t.TID)), cldExited, int32(code)))
}

// groupTraceStop is a traced thread's part of a group stop, with r: its
// tracer sees it; CONT lets it run though its process is stopped, LISTEN
// keeps it stopped until SIGCONT (a seized tracee then stops once more
// with PTRACE_EVENT_STOP).
func (t *Thread) groupTraceStop(r Regs) {
	p, s := t.p, t.p.sys
	p.mu.Lock()
	sig := p.stopSig
	t.stopGen = p.contCh // seen: holdStopped lets it go from now on
	p.mu.Unlock()
	s.mu.Lock()
	event := 0
	if t.seized {
		event = ptraceEventStop
	}
	s.mu.Unlock()
	orig := int64(-1)
	cmd, alive := t.stopForTracerCmd(&r, &orig, sig, event, tstopGroup, sigInfo{signo: int32(sig)})
	if !alive {
		return
	}
	if cmd.listen {
		if !p.waitContinue() {
			return
		}
		if _, alive := t.stopForTracer(&r, -1, sigTRAP, ptraceEventStop, tstopEvent, sigInfo{signo: sigTRAP}); !alive {
			return
		}
	}
	if next, act, info := t.takeSignal(); next != 0 {
		if !t.signal(next, act, info, &r, -1) {
			return
		}
	} else {
		t.resume(&r)
	}
	t.release(r)
}

// tracerLetGo: t is traced and its tracer has seen p's current group stop.
func (t *Thread) tracerLetGo() bool {
	p := t.p
	p.mu.Lock()
	seen := p.stopped && t.stopGen == p.contCh
	p.mu.Unlock()
	return seen && t.traced()
}
