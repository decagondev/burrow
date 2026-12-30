package proc

// ptrace.go - ptrace(2) (W35-S02): attaching (PTRACE_TRACEME, ATTACH with
// its SIGSTOP, SEIZE without one), PTRACE_INTERRUPT, KILL, SETOPTIONS (the
// events are ptraceevent.go's, S03), GETEVENTMSG and GETSIGINFO; the
// requests that let a tracee go are ptracesys.go's (CONT, SYSCALL,
// SINGLESTEP, DETACH, LISTEN), the register and memory requests
// ptraceregs.go's and ptracemem.go's. A tracer traces threads (TIDs); the stop itself is
// ptracestop.go. Who may trace whom is Linux's rule without Yama: root, or
// a caller whose real ids are the target's real, effective and saved ones,
// on a dumpable process (PR_SET_DUMPABLE; a set-id execve or changed ids
// make it not). Must never: let a process trace itself or its own thread
// group, or a request act on a tracee that is not stopped (but KILL and
// INTERRUPT). Docs: WAVE-35-debugging.md (S02), POSIX_COVERAGE.md
// (Debugging).

import (
	"encoding/binary"
	"syscall"
)

// ptrace requests (Linux x86-64).
const (
	ptTraceme     = 0
	ptPeekText    = 1
	ptPeekData    = 2
	ptPeekUser    = 3
	ptPokeText    = 4
	ptPokeData    = 5
	ptPokeUser    = 6
	ptCont        = 7
	ptKill        = 8
	ptGetRegs     = 12
	ptSetRegs     = 13
	ptGetFPRegs   = 14
	ptSetFPRegs   = 15
	ptAttach      = 16
	ptDetach      = 17
	ptSetOptions  = 0x4200
	ptGetEventMsg = 0x4201
	ptGetSiginfo  = 0x4202
	ptGetRegset   = 0x4204
	ptSetRegset   = 0x4205
	ptSeize       = 0x4206
	ptInterrupt   = 0x4207

	ptOptionsAll = 0xFF | 0x00100000 | 0x00200000 // TRACESYSGOOD..TRACESECCOMP, EXITKILL, SUSPEND_SECCOMP

	prGetDumpable = 3 // prctl options
	prSetDumpable = 4
)

// ptrace(request, pid, addr, data).
func sysPtraceFn(t *Thread, a [6]uint64) (int64, bool) {
	req, pid, addr, data := a[0], int(int32(a[1])), a[2], a[3]
	if pid > 0 { // W39-S03: the tracer's number
		if pid = t.p.in(pid); pid == 0 {
			return ok(-int64(syscall.ESRCH))
		}
	}
	switch req {
	case ptTraceme:
		return ok(t.traceMe())
	case ptAttach, ptSeize:
		return ok(t.p.attach(pid, req == ptSeize, addr, data))
	}
	tr, e := t.p.tracee(pid, req == ptKill || req == ptInterrupt)
	if e != 0 {
		return ok(e)
	}
	switch req {
	case ptKill:
		tr.p.send(sigKILL, sigInfo{signo: sigKILL, code: siKernel})
		return ok(0)
	case ptInterrupt:
		return ok(t.p.interrupt(tr))
	case ptCont, ptDetach, ptSyscall, ptSingleStep, ptListen:
		return ok(t.p.ptraceResume(tr, req, data))
	case ptGetSyscallInfo:
		return ok(t.p.syscallInfo(tr, addr, data))
	case ptSetOptions:
		if data&^ptOptionsAll != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		t.p.sys.mu.Lock()
		tr.options = data
		t.p.sys.mu.Unlock()
		return ok(0)
	case ptGetEventMsg:
		tr.p.mu.Lock()
		msg := tr.eventMsg
		tr.p.mu.Unlock()
		return ok(t.p.putWord(data, msg))
	case ptGetSiginfo:
		return ok(t.p.getSiginfo(tr, data))
	}
	return ok(t.p.ptraceData(tr, req, addr, data))
}

// putWord writes v at va in p's memory (PEEK*'s and GETEVENTMSG's answer).
func (p *Process) putWord(va, v uint64) int64 {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	return errno(p.mem.CopyOut(va, b[:]))
}

// traceMe makes t's parent its tracer (PTRACE_TRACEME), on t's own
// credentials: the parent's would count for it after it dropped them, or
// for a set-id parent its user controls (Linux's CVE-2019-13272).
func (t *Thread) traceMe() int64 {
	p, s := t.p, t.p.sys
	s.mu.Lock()
	parent := s.byPID[p.PPID]
	s.mu.Unlock()
	if parent == nil || parent.TID() == 0 { // the kernel's init would never answer
		return -int64(syscall.EPERM)
	}
	return parent.link(t, p.Cred(), false, 0)
}

// attach makes p the tracer of thread tid: PTRACE_ATTACH sends it SIGSTOP,
// PTRACE_SEIZE (addr 0, data its options) does not.
func (p *Process) attach(tid int, seize bool, addr, data uint64) int64 {
	if seize && (addr != 0 || data&^ptOptionsAll != 0) {
		return -int64(syscall.EIO)
	}
	tr := p.sys.threadOf(tid)
	if tr == nil {
		return -int64(syscall.ESRCH)
	}
	if e := p.attachTo(tr, seize, data); e != 0 {
		return e
	}
	if !seize {
		tr.send(sigSTOP, sigInfo{signo: sigSTOP, code: siKernel})
	}
	return 0
}

// attachTo links p to tr if it may trace it, waiting for an execve of tr's
// process to be over first: the ids asked about are the new program's.
func (p *Process) attachTo(tr *Thread, seize bool, options uint64) int64 {
	if tr.p == p {
		return -int64(syscall.EPERM)
	}
	tr.p.execMu.Lock()
	defer tr.p.execMu.Unlock()
	if tr.gone() {
		return -int64(syscall.ESRCH)
	}
	if _, may := p.sys.mayPtrace(p, tr.p); !may {
		return -int64(syscall.EPERM)
	}
	return p.link(tr, p.Cred(), seize, options)
}

// tracedUnsafe says whether t has a tracer whose credentials held no CAP_SYS_PTRACE in
// ns when it attached: Linux's ptracer_capable, turned round (BUG-0255).
func (t *Thread) tracedUnsafe(ns *userNS) bool {
	s := t.p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	return t.tracer != nil && !t.tracerCred.nsCapable(ns, capSysPtrace)
}

// link makes p the tracer of tr, with cred as what it may trace by
// (tracedUnsafe); EPERM if tr has one.
func (p *Process) link(tr *Thread, cred Cred, seize bool, options uint64) int64 {
	s := p.sys
	s.mu.Lock()
	if tr.tracer != nil || p.exited {
		s.mu.Unlock()
		return -int64(syscall.EPERM)
	}
	tr.tracer, tr.tracerCred, tr.seized, tr.options, tr.traceNote, tr.traceGone = p, cred, seize, options, 0, false
	if p.tracees == nil {
		p.tracees = map[int]*Thread{}
	}
	p.tracees[tr.TID] = tr
	s.mu.Unlock()
	tr.p.mu.Lock()
	tr.p.traced++
	tr.p.mu.Unlock()
	tr.p.mem.askForFutexes(false) // W55-S03: the tracer sees every call
	return 0
}

// untrace ends p's tracing of tr (PTRACE_DETACH, the tracer's exit).
func (p *Process) untrace(tr *Thread) {
	s := p.sys
	s.mu.Lock()
	if tr.tracer != p {
		s.mu.Unlock()
		return
	}
	tr.tracer, tr.traceNote = nil, 0
	delete(p.tracees, tr.TID)
	s.mu.Unlock()
	tr.p.mu.Lock()
	if !tr.exited { // a thread that exited alone was counted out then (ptraceevent.go)
		tr.p.traced--
	}
	tr.sysTrace, tr.stepping = false, false
	tr.p.mu.Unlock()
}

// untraceAll lets every tracee of p go: p is ending.
func (p *Process) untraceAll() {
	s := p.sys
	s.mu.Lock()
	var all []*Thread
	var kill []bool
	for _, tr := range p.tracees {
		all, kill = append(all, tr), append(kill, tr.options&optExitKill != 0)
	}
	s.mu.Unlock()
	for i, tr := range all {
		p.untrace(tr)
		if kill[i] { // PTRACE_O_EXITKILL (W35-S03)
			tr.p.send(sigKILL, sigInfo{signo: sigKILL, code: siKernel})
			continue
		}
		tr.resumeTracee(traceCmd{own: true})
	}
}

// tracee is the thread tid that p traces, stopped for it unless anyState;
// -ESRCH otherwise, as Linux says.
func (p *Process) tracee(tid int, anyState bool) (*Thread, int64) {
	s := p.sys
	s.mu.Lock()
	tr := p.tracees[tid]
	s.mu.Unlock()
	if tr == nil {
		return nil, -int64(syscall.ESRCH)
	}
	if anyState {
		return tr, 0
	}
	tr.p.mu.Lock()
	st := tr.stoppedForTracerLocked()
	tr.p.mu.Unlock()
	if st == nil {
		return nil, -int64(syscall.ESRCH)
	}
	return tr, 0
}

// interrupt is PTRACE_INTERRUPT: a seized tracee stops at its next return
// to ring 3; a blocking call it is in ends and runs again after the stop.
func (p *Process) interrupt(tr *Thread) int64 {
	p.sys.mu.Lock()
	seized := tr.seized
	p.sys.mu.Unlock()
	if !seized {
		return -int64(syscall.EIO)
	}
	q := tr.p
	q.mu.Lock()
	if tr.tstop == nil && !tr.exited {
		tr.interruptAsked = true
		tr.wakeLocked()
	}
	q.mu.Unlock()
	p.sys.nu.Interrupt(tr.nt)
	return 0
}

// threadOf finds the thread with Linux id tid in any process.
func (s *System) threadOf(tid int) *Thread {
	s.mu.Lock()
	procs := make([]*Process, 0, len(s.byPID))
	q := s.byPID[tid]
	for _, p := range s.byPID {
		procs = append(procs, p)
	}
	s.mu.Unlock()
	if q != nil {
		procs = append([]*Process{q}, procs...)
	}
	for _, p := range procs {
		p.mu.Lock()
		t := p.threads[tid]
		p.mu.Unlock()
		if t != nil && !t.exited {
			return t
		}
	}
	return nil
}

// mayPtrace is Linux's __ptrace_may_access without Yama: from is root, or
// its real ids are to's real, effective and saved ones and to is dumpable,
// or from holds CAP_SYS_PTRACE. The memory it answers with is the one the
// answer is about: read apart, an execve could put a set-id program's in
// between (BUG-0272).
func (s *System) mayPtrace(from, to *Process) (*Mem, bool) {
	fc := from.Cred()
	to.mu.Lock()
	tc, dumpable, mem := to.cred.clone(), !to.undumpable, to.mem
	to.mu.Unlock()
	if fc.nsCapable(tc.User, capSysPtrace) { // W41-S08: in the target's user namespace
		return mem, true
	}
	u, g := fc.UID[idReal], fc.GID[idReal]
	return mem, dumpable &&
		u == tc.UID[idReal] && u == tc.UID[idEff] && u == tc.UID[idSaved] &&
		g == tc.GID[idReal] && g == tc.GID[idEff] && g == tc.GID[idSaved]
}

// getSiginfo is PTRACE_GETSIGINFO: the siginfo of the signal tr stopped for.
func (p *Process) getSiginfo(tr *Thread, va uint64) int64 {
	tr.p.mu.Lock()
	st := tr.stoppedForTracerLocked()
	var info sigInfo
	if st != nil {
		info = st.info
	}
	seized := tr.seized
	tr.p.mu.Unlock()
	switch {
	case st == nil:
		return -int64(syscall.ESRCH)
	case st.kind == tstopGroup && !seized:
		return -int64(syscall.EINVAL) // how strace tells a group stop from a signal's (BUG-0327)
	}
	b := make([]byte, siginfoSize)
	if info.signo == 0 {
		info.signo = int32(st.sig)
	}
	putSiginfo(b, info)
	return errno(p.mem.CopyOut(va, b))
}

func init() { ttable[101] = sysPtraceFn }
