package proc

// ptracestop.go - the ptrace stop (W35-S02): a traced thread that is about
// to take a signal (every one but SIGKILL), that a fault or an exec stops,
// or that PTRACE_INTERRUPT asks to stop, hands its registers to a
// goroutine that waits for its tracer's answer, as a group stop does
// (stop.go). The tracer reads and writes those registers (ptraceregs.go)
// while it waits; PTRACE_CONT and PTRACE_DETACH send the signal to deliver
// (0: none), and only then does signal.go build a frame or take the
// default action. The tracer hears through wait4/waitid (the tracee's TID,
// status sig<<8|0x7F) and SIGCHLD with CLD_TRAPPED. A call a signal
// interrupted shows RAX -ERESTARTSYS (or -ERESTARTNOHAND) in the stop and
// runs again unless a handler without SA_RESTART runs, as on Linux. Must
// never: wait on the dispatcher, hold a lock while waiting, or keep a
// stopped thread from SIGKILL. Docs: WAVE-35-debugging.md (S02),
// POSIX_COVERAGE.md (Debugging), PIT-146, PIT-147.

const (
	cldTrapped = 4 // si_code of a ptrace stop's SIGCHLD and waitid siginfo

	errRestartSys    = 512 // Linux's ERESTARTSYS: again unless a handler without SA_RESTART runs
	errRestartNoHand = 514 // ERESTARTNOHAND: again unless any handler runs

	ptraceEventStop = 128 // PTRACE_EVENT_STOP: a PTRACE_INTERRUPT stop
)

// traceStop is a thread held for its tracer (p.mu guards it).
type traceStop struct {
	regs     Regs  // what the thread goes back to ring 3 with
	orig     int64 // orig_rax: the call's number, -1 outside a call
	sig      int   // the signal it stopped for
	kind     int   // tstopSignal, tstopSysEntry, ... (W35-S03)
	info     sigInfo
	forcedTF bool          // regs' TF is the tracer's single step (ptracesys.go)
	cont     chan traceCmd // the tracer's answer (capacity 1)
	resumed  bool          // answered: no longer a stop the tracer may use
}

// Kinds of ptrace stop (W35-S03): what PTRACE_GET_SYSCALL_INFO and
// PTRACE_LISTEN look at.
const (
	tstopSignal   = iota // a signal-delivery stop
	tstopSysEntry        // PTRACE_SYSCALL's stop before a call
	tstopSysExit         // ...and after it
	tstopEvent           // PTRACE_EVENT_* (and PTRACE_INTERRUPT's)
	tstopGroup           // a group stop seen by the tracer
)

// traceCmd is how the tracer lets a stopped tracee go.
type traceCmd struct {
	sig      int  // the signal to deliver, 0 for none
	own      bool // the stop's own signal instead: its tracer ended, as Linux delivers it then
	kill     bool
	sysTrace bool // W35-S03: PTRACE_SYSCALL
	step     bool // PTRACE_SINGLESTEP
	listen   bool // PTRACE_LISTEN: stay in the group stop
}

// traced: t has a tracer.
func (t *Thread) traced() bool {
	s := t.p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	return t.tracer != nil
}

// holdsThreads: p's threads may be held (a group stop or a tracer), so the
// dispatcher leaves its calls to goroutines (quick.go).
func (p *Process) holdsThreads() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopped || p.traced > 0 || p.dumping.Load() // W44-S05: a core is being written (coredump.go)
}

// stopForTracer holds t with registers r (updated with the tracer's
// changes) until its tracer answers: the signal to deliver and true, or
// false once the process has ended. Untraced by now, it returns sig.
func (t *Thread) stopForTracer(r *Regs, orig int64, sig, event, kind int, info sigInfo) (int, bool) {
	cmd, alive := t.stopForTracerCmd(r, &orig, sig, event, kind, info)
	switch {
	case !alive:
		return 0, false
	case cmd.own:
		return sig, true
	}
	return cmd.sig, true
}

// stopForTracerCmd is stopForTracer with the tracer's whole answer; *orig
// (orig_rax) is updated with the tracer's changes too.
func (t *Thread) stopForTracerCmd(r *Regs, orig *int64, sig, event, kind int, info sigInfo) (traceCmd, bool) {
	p, s := t.p, t.p.sys
	st := &traceStop{regs: *r, orig: *orig, sig: sig, kind: kind, info: info, cont: make(chan traceCmd, 1)}
	p.mu.Lock()
	st.forcedTF = t.forcedTF
	if p.exited {
		p.mu.Unlock()
		return traceCmd{}, false
	}
	if (p.pending|t.pending)&bit(sigKILL) != 0 { // SIGKILL never waits for a tracer
		p.mu.Unlock()
		p.exit(0, sigKILL, "")
		return traceCmd{}, false
	}
	t.tstop = st
	p.mu.Unlock()
	s.mu.Lock()
	tracer := t.tracer
	if tracer != nil {
		t.traceNote = event<<16 | sig<<8 | 0x7F
		tracer.childExited() // its waits look again
	}
	s.mu.Unlock()
	if tracer == nil {
		p.mu.Lock()
		t.tstop = nil
		p.mu.Unlock()
		return traceCmd{own: true}, true
	}
	tracer.send(sigCHLD, chldInfo(p, int32(tracer.out(t.TID)), cldTrapped, int32(sig)))
	var cmd traceCmd
	select {
	case cmd = <-st.cont:
	case <-p.done:
		return traceCmd{}, false
	}
	p.mu.Lock()
	*r, *orig, t.tstop = st.regs, st.orig, nil
	p.mu.Unlock()
	s.mu.Lock()
	t.traceNote = 0
	s.mu.Unlock()
	if cmd.kill {
		p.exit(0, sigKILL, "")
		return traceCmd{}, false
	}
	return cmd, true
}

// stoppedForTracerLocked is t's stop if its tracer may use it (p.mu held).
func (t *Thread) stoppedForTracerLocked() *traceStop {
	if st := t.tstop; st != nil && !st.resumed {
		return st
	}
	return nil
}

// resumeTracee answers t's stop with cmd; false if t is not stopped.
func (t *Thread) resumeTracee(cmd traceCmd) bool {
	p := t.p
	p.mu.Lock()
	defer p.mu.Unlock()
	st := t.stoppedForTracerLocked()
	if st == nil {
		return false
	}
	st.resumed = true
	st.apply(t, cmd) // W35-S03: PTRACE_SYSCALL and SINGLESTEP (ptracesys.go)
	st.cont <- cmd
	return true
}

// killTracedLocked wakes every thread of p held for a tracer so that it
// dies (SIGKILL; p.mu held).
func (p *Process) killTracedLocked() {
	for _, t := range p.threads {
		if st := t.stoppedForTracerLocked(); st != nil {
			st.resumed = true
			st.cont <- traceCmd{kill: true}
		}
	}
}

// signal delivers sig with act at r, which is written back: a traced
// thread stops for its tracer first, in a goroutine that also answers it.
// nr is the call a signal interrupted (-1 outside one). false: there is no
// answer for the caller to send.
func (t *Thread) signal(sig int, act sigaction, info sigInfo, r *Regs, nr int64) bool {
	if sig != sigKILL && t.traced() {
		go t.signalStop(sig, info, *r, nr, false)
		return false
	}
	t.restartFor(r, nr, sig, act)
	return t.deliver(sig, act, info, r)
}

// signalStop is a signal-delivery stop: the tracer's choice is delivered
// (a fault's own signal as a fault: it cannot be ignored), then t goes on.
func (t *Thread) signalStop(sig int, info sigInfo, r Regs, nr int64, fault bool) {
	p := t.p
	orig := sig
	sig, alive := t.stopForTracer(&r, nr, sig, 0, tstopSignal, info)
	if !alive {
		return
	}
	var act sigaction
	if sig != 0 {
		if sig != orig { // the tracer's own signal: sent by it, as Linux says
			info = sigInfo{signo: int32(sig), code: siUser}
		}
		p.mu.Lock()
		a, blocked := p.actions[sig], t.sigMask&bit(sig) != 0
		p.mu.Unlock()
		switch {
		case fault && sig == orig && (a.handler == sigDFL || a.handler == sigIGN || blocked):
			p.exit(0, sig, info.what+" (traced)")
			return
		case blocked: // pending again until it is unblocked, as Linux queues it
			t.send(sig, info)
			sig = 0
		}
	}
	if sig == 0 {
		t.restartFor(&r, nr, 0, sigaction{})
		t.resume(&r)
	} else {
		act = t.actionFor(sig)
		t.restartFor(&r, nr, sig, act)
		stepping := t.leaveStep(&r, act) // W35-S03 (ptracesys.go)
		if !t.deliver(sig, act, info, &r) {
			return
		}
		if stepping && !t.stopAtHandler(&r) {
			return
		}
	}
	t.release(r)
}

func (t *Thread) actionFor(sig int) sigaction {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	return t.p.actions[sig]
}

// eventStop is a PTRACE_INTERRUPT stop (PTRACE_EVENT_STOP): the tracer's
// signal is ignored, as Linux ignores it there.
func (t *Thread) eventStop(r Regs, nr int64) {
	if _, alive := t.stopForTracer(&r, nr, sigTRAP, ptraceEventStop, tstopEvent, sigInfo{signo: sigTRAP}); !alive {
		return
	}
	t.restartFor(&r, nr, 0, sigaction{})
	t.resume(&r)
	t.release(r)
}

// takeInterrupt says whether PTRACE_INTERRUPT asked t to stop, once.
func (t *Thread) takeInterrupt() bool {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	asked := t.interruptAsked
	t.interruptAsked = false
	return asked
}

// release lets t go on from r: held while its process is stopped, else
// answered.
func (t *Thread) release(r Regs) {
	if !t.holdStopped(r) {
		t.p.sys.nu.Reply(t.nt, int64(r.RAX))
	}
}
