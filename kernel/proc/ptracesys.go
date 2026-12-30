package proc

// ptracesys.go - how a tracer lets a tracee go (W35-S03): PTRACE_CONT,
// SYSCALL, SINGLESTEP, DETACH and LISTEN; the system-call stops
// PTRACE_SYSCALL asks for (before a call, where the tracer may change it or
// skip it with orig_rax -1, and after it), PTRACE_GET_SYSCALL_INFO, and the
// single step: SINGLESTEP sets TF in the stop's registers (hidden from
// GETREGS and from signal frames, Linux's TIF_FORCED_TF), the #DB after
// one instruction is a SIGTRAP stop (system.go), and a step over a SYSCALL
// instruction is reported where the call returns (PIT-145). Every call of
// a traced process comes here from the dispatcher's goroutine for it, never
// the dispatcher itself (quick.go declines traced processes). Must never:
// run a call the tracer skipped, or leave TF in a fork child's registers.
// Docs: WAVE-35-debugging.md (S03), POSIX_COVERAGE.md (Debugging).

import (
	"encoding/binary"
	"syscall"
)

const (
	ptSingleStep     = 9
	ptSyscall        = 24
	ptListen         = 0x4208
	ptGetSyscallInfo = 0x420E

	optSysGood  = 1        // PTRACE_O_TRACESYSGOOD: syscall stops say SIGTRAP|0x80
	optExitKill = 0x100000 // PTRACE_O_EXITKILL

	rflagsTF       = 0x100
	trapBrkpt      = 1 // si_code of SIGTRAP: a breakpoint (a step over SYSCALL)
	trapTrace      = 2 // ...and a single step (#DB)
	auditArchAMD64 = 0xC000003E

	eventMsgSysEntry = 1 // PTRACE_GETEVENTMSG at a syscall stop, as Linux
	eventMsgSysExit  = 2
)

// ptraceResume is CONT, SYSCALL, SINGLESTEP, DETACH and LISTEN on tr.
func (p *Process) ptraceResume(tr *Thread, req, data uint64) int64 {
	if data > nSig {
		return -int64(syscall.EIO)
	}
	cmd := traceCmd{sig: int(data), sysTrace: req == ptSyscall, step: req == ptSingleStep}
	switch req {
	case ptDetach:
		tr.clearDebug() // W35-S06: as Linux's ptrace_detach, while it is held
		p.untrace(tr)
	case ptListen:
		p.sys.mu.Lock()
		seized := tr.seized
		p.sys.mu.Unlock()
		tr.p.mu.Lock()
		st := tr.stoppedForTracerLocked()
		inGroup := st != nil && st.kind == tstopGroup
		tr.p.mu.Unlock()
		if !seized || !inGroup {
			return -int64(syscall.EIO)
		}
		cmd = traceCmd{listen: true}
	}
	if !tr.resumeTracee(cmd) {
		return -int64(syscall.ESRCH)
	}
	return 0
}

// apply takes the tracer's answer into the stop (p.mu held): the step's TF.
func (st *traceStop) apply(t *Thread, cmd traceCmd) {
	t.sysTrace, t.stepping = cmd.sysTrace, cmd.step
	switch {
	case cmd.step && st.regs.RFLAGS&rflagsTF == 0:
		st.regs.RFLAGS |= rflagsTF
		st.forcedTF = true
	case !cmd.step && st.forcedTF:
		st.regs.RFLAGS &^= rflagsTF
		st.forcedTF = false
	}
	t.forcedTF = st.forcedTF
}

// isTraced: some thread of p has a tracer.
func (p *Process) isTraced() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.traced > 0
}

// sysTracing: t stops around its calls (PTRACE_SYSCALL).
func (t *Thread) sysTracing() bool {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	return t.sysTrace
}

// tracedCall serves request req of a thread of a traced process: the
// stops PTRACE_SYSCALL asks for around the call, and a single step's
// SIGTRAP after it.
func (t *Thread) tracedCall(req Request) {
	s := t.p.sys
	nr, args := int64(req.Nr), req.Args
	var r Regs
	if t.sysTracing() {
		if s.nu.Regs(t.nt, &r, false) != nil {
			return // gone meanwhile
		}
		r.RAX = negErrno(int64(syscall.ENOSYS)) // what the entry stop shows, as Linux
		if !t.sysStop(&r, &nr, tstopSysEntry) {
			return
		}
		args = [6]uint64{r.RDI, r.RSI, r.RDX, r.R10, r.R8, r.R9}
		t.resume(&r) // the tracer's registers, before the call reads them
	}
	var res int64
	if nr < 0 { // skipped: the tracer's RAX is the answer
		res = int64(r.RAX)
	} else {
		var exited bool
		t.enter(uint64(nr))
		res, exited = t.syscall(uint64(nr), args)
		t.leave(res)
		if exited {
			return
		}
	}
	if t.sysTracing() { // a skipped call has its exit stop too, as on Linux
		if s.nu.Regs(t.nt, &r, false) != nil {
			return
		}
		r.RAX = uint64(res)
		t.interrupted(&r, res, uint64(nr)) // strace's ERESTARTSYS
		if !t.sysStop(&r, &nr, tstopSysExit) {
			return
		}
		if res = int64(r.RAX); res == -errRestartSys || res == -errRestartNoHand {
			res = -int64(syscall.EINTR) // finish applies the restart rules again
		}
		t.resume(&r)
	}
	t.stepOverCall()
	t.finish(res, uint64(nr))
}

// sysStop is a syscall stop (kind tstopSysEntry or tstopSysExit) with r and
// orig_rax *nr; a signal the tracer gives is sent, as Linux does there.
func (t *Thread) sysStop(r *Regs, nr *int64, kind int) bool {
	s := t.p.sys
	sig := sigTRAP
	s.mu.Lock()
	if t.options&optSysGood != 0 {
		sig |= 0x80
	}
	s.mu.Unlock()
	t.p.mu.Lock()
	t.eventMsg = eventMsgSysEntry
	if kind == tstopSysExit {
		t.eventMsg = eventMsgSysExit
	}
	t.p.mu.Unlock()
	cmd, alive := t.stopForTracerCmd(r, nr, sig, 0, kind, sigInfo{signo: sigTRAP, code: int32(sig)})
	if alive && cmd.sig != 0 && !cmd.own {
		t.send(cmd.sig, sigInfo{signo: int32(cmd.sig), code: siKernel})
	}
	return alive
}

// stepOverCall: a thread single-stepped onto a SYSCALL instruction stops
// with SIGTRAP where the call returns, one step, as Linux reports it; the
// TF its registers keep traps only after the next instruction.
func (t *Thread) stepOverCall() {
	t.p.mu.Lock()
	step := t.stepping
	t.p.mu.Unlock()
	if step {
		t.send(sigTRAP, sigInfo{signo: sigTRAP, code: trapBrkpt})
	}
}

// clearForcedTF takes the tracer's TF out of r, registers t's program or a
// child of it would see (a signal frame, fork's child).
func (t *Thread) clearForcedTF(r *Regs) {
	t.p.mu.Lock()
	forced := t.forcedTF
	t.p.mu.Unlock()
	if forced {
		r.RFLAGS &^= rflagsTF
	}
}

// leaveStep: a handler is about to run for t, stepping or not; the frame
// keeps the program's flags, without the tracer's TF. It says whether t
// was single-stepping.
func (t *Thread) leaveStep(r *Regs, act sigaction) bool {
	if act.handler == sigDFL || act.handler == sigIGN {
		return false
	}
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	if t.forcedTF {
		r.RFLAGS &^= rflagsTF
		t.forcedTF = false
	}
	return t.stepping
}

// stopAtHandler stops a stepping t at its handler's first instruction (r),
// as Linux does; false once its process has ended.
func (t *Thread) stopAtHandler(r *Regs) bool {
	if _, alive := t.stopForTracer(r, -1, sigTRAP, 0, tstopSignal, sigInfo{signo: sigTRAP, code: siKernel}); !alive {
		return false
	}
	return t.resume(r)
}

// syscallInfo is PTRACE_GET_SYSCALL_INFO: struct ptrace_syscall_info, at
// most size bytes of it at va; the answer is its whole size.
func (p *Process) syscallInfo(tr *Thread, size, va uint64) int64 {
	var b [88]byte
	n := uint64(24) // op, arch, instruction and stack pointers
	if e := tr.withStop(func(st *traceStop) int64 {
		le := binary.LittleEndian
		le.PutUint32(b[4:], auditArchAMD64)
		le.PutUint64(b[8:], st.regs.RIP)
		le.PutUint64(b[16:], st.regs.RSP)
		r := &st.regs
		switch st.kind {
		case tstopSysEntry:
			b[0], n = 1, 24+8+6*8
			le.PutUint64(b[24:], uint64(st.orig))
			for i, v := range []uint64{r.RDI, r.RSI, r.RDX, r.R10, r.R8, r.R9} {
				le.PutUint64(b[32+8*i:], v)
			}
		case tstopSysExit:
			b[0], n = 2, 24+8+1
			le.PutUint64(b[24:], r.RAX)
			if v := int64(r.RAX); v < 0 && v >= -4095 {
				b[32] = 1
			}
		case tstopEvent:
			if st.info.code>>8 != eventSeccomp {
				break
			}
			b[0], n = 3, 24+8+6*8+4 // PTRACE_SYSCALL_INFO_SECCOMP (BUG-0327)
			le.PutUint64(b[24:], uint64(st.orig))
			for i, v := range []uint64{r.RDI, r.RSI, r.RDX, r.R10, r.R8, r.R9} {
				le.PutUint64(b[32+8*i:], v)
			}
			le.PutUint32(b[80:], uint32(tr.eventMsg)) // the filter's data
		}
		return 0
	}); e != 0 {
		return e
	}
	if size > n {
		size = n
	}
	if err := p.mem.CopyOut(va, b[:size]); err != nil {
		return errno(err)
	}
	return int64(n)
}
