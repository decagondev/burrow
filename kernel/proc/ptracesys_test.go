package proc_test

// ptracesys_test.go - W35-S03: PTRACE_SYSCALL's entry and exit stops with
// TRACESYSGOOD and GET_SYSCALL_INFO, a call changed and one skipped at its
// entry; PTRACE_O_TRACEFORK, the child traced from its first instruction
// (started held) with its SIGSTOP stop and GETEVENTMSG; SINGLESTEP's TF in
// the thread but not in GETREGS, a #DB as a SIGTRAP stop, a step over a
// system call reported where it returns, and CONT taking TF away.

import (
	"testing"

	"burrow/kernel/proc"
)

const (
	ptSingleStep, ptSyscall, ptSetOptions, ptGetEventMsg, ptGetSyscallInfo = 9, 24, 0x4200, 0x4201, 0x420E

	sysGoodStop = (sigTRAP|0x80)<<8 | 0x7F
	rflagsTF    = 0x100
)

// tracedStopped forks a child of p that PTRACE_TRACEMEs and stops with
// SIGSTOP; its pid and thread.
func (r *rig) tracedStopped(p *proc.Process) (int64, uint64) {
	r.t.Helper()
	child, kid := r.forkChild(p, p.TID())
	if e := r.callAs(kid, nrPtrace, ptTraceme); e != 0 {
		r.t.Fatalf("PTRACE_TRACEME = %d", e)
	}
	r.sys.Kill(child, sigSTOP)
	if got, st := r.waitTrace(p, int(child), 0); got != child || st != sigSTOP<<8|0x7F {
		r.t.Fatalf("wait4 = %d, status %#x, want the SIGSTOP stop", got, st)
	}
	return child, kid
}

// idle waits until tid's request is answered (a stop's answer is no reply).
func (r *rig) idle(tid uint64) {
	r.t.Helper()
	r.waitFor(func() bool { return !r.nu.Busy(tid) })
}

// syscallInfo is PTRACE_GET_SYSCALL_INFO's size, op and first word after
// the pointers (entry: nr; exit: rval).
func (r *rig) syscallInfo(p *proc.Process, pid int64) (int64, byte, uint64) {
	r.t.Helper()
	n := r.pt(p, ptGetSyscallInfo, uint64(pid), 88, regsVA+2048)
	b := read(p, regsVA+2048, 88)
	return n, b[0], le.Uint64(b[24:])
}

// setOrig writes orig_rax (and rax) of pid's stop through GETREGS/SETREGS.
func (r *rig) setOrig(p *proc.Process, pid int64, orig, rax uint64) {
	r.t.Helper()
	r.regsOf(p, int(pid))
	b := read(p, regsVA, 216)
	le.PutUint64(b[15*8:], orig)
	le.PutUint64(b[10*8:], rax)
	r.put(p, regsVA, b)
	if e := r.pt(p, ptSetRegs, uint64(pid), 0, regsVA); e != 0 {
		r.t.Fatalf("SETREGS = %d", e)
	}
}

func TestPtraceSyscallStops(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child, kid := r.tracedStopped(p)
	pid := uint64(child)
	if e := r.pt(p, ptSetOptions, pid, 0, 1); e != 0 { // TRACESYSGOOD
		t.Fatalf("SETOPTIONS = %d", e)
	}
	r.pt(p, ptSyscall, pid, 0, 0)
	r.idle(kid) // the SIGSTOP's interrupt stop is answered
	r.nu.Inject(proc.Request{TID: kid, Nr: 39})
	if got, st := r.waitTrace(p, int(child), 0); got != child || st != sysGoodStop {
		t.Fatalf("entry: wait4 = %d, status %#x, want SIGTRAP|0x80", got, st)
	}
	if n, op, nr := r.syscallInfo(p, child); n != 80 || op != 1 || nr != 39 {
		t.Errorf("entry info: size %d op %d nr %d, want 80 1 39", n, op, nr)
	}
	if u := r.regsOf(p, int(child)); int64(u[10]) != -38 || u[15] != 39 {
		t.Errorf("entry rax %d orig_rax %d, want -ENOSYS and 39", int64(u[10]), u[15])
	}
	r.setOrig(p, child, 110, 0) // getpid becomes getppid
	r.pt(p, ptSyscall, pid, 0, 0)
	if _, st := r.waitTrace(p, int(child), 0); st != sysGoodStop {
		t.Fatalf("exit: status %#x", st)
	}
	if n, op, rv := r.syscallInfo(p, child); n != 33 || op != 2 || rv != uint64(p.PID) {
		t.Errorf("exit info: size %d op %d rval %d, want 33 2 %d", n, op, rv, p.PID)
	}
	r.pt(p, ptSyscall, pid, 0, 0)
	if v := r.await(kid); v != int64(p.PID) {
		t.Errorf("the changed call answered %d, want getppid's %d", v, p.PID)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 102})
	if _, st := r.waitTrace(p, int(child), 0); st != sysGoodStop {
		t.Fatalf("second entry: status %#x", st)
	}
	r.setOrig(p, child, ^uint64(0), 4242) // skipped, answered 4242
	r.pt(p, ptSyscall, pid, 0, 0)
	if _, st := r.waitTrace(p, int(child), 0); st != sysGoodStop {
		t.Fatalf("skipped call's exit stop: status %#x", st)
	}
	r.pt(p, ptCont, pid, 0, 0)
	if v := r.await(kid); v != 4242 {
		t.Errorf("the skipped call answered %d, want 4242", v)
	}
	r.sys.Kill(child, sigKILL)
}

func TestPtraceForkFollowed(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child, kid := r.tracedStopped(p)
	pid := uint64(child)
	r.pt(p, ptSetOptions, pid, 0, 2) // TRACEFORK
	r.pt(p, ptCont, pid, 0, 0)
	r.idle(kid)
	r.nu.Inject(proc.Request{TID: kid, Nr: 57})
	if got, st := r.waitTrace(p, int(child), 0); got != child || st != 1<<16|sigTRAP<<8|0x7F {
		t.Fatalf("wait4 = %d, status %#x, want PTRACE_EVENT_FORK", got, st)
	}
	r.pt(p, ptGetEventMsg, pid, 0, regsVA)
	gpid := int64(le.Uint64(read(p, regsVA, 8)))
	if got, st := r.waitTrace(p, int(gpid), 0); got != gpid || st != sigSTOP<<8|0x7F {
		t.Fatalf("the new child (%d): wait4 = %d, status %#x, want its first SIGSTOP stop", gpid, got, st)
	}
	gkid := r.newestThread(kid)
	if !r.nu.Busy(gkid) {
		t.Fatal("the followed child runs before its tracer lets it")
	}
	r.pt(p, ptCont, pid, 0, 0)
	if v := r.await(kid); v != gpid {
		t.Errorf("fork answered %d, want %d", v, gpid)
	}
	r.pt(p, ptCont, uint64(gpid), 0, 0)
	r.idle(gkid) // its first stop answered: it runs
	r.sys.Kill(gpid, sigKILL)
	r.sys.Kill(child, sigKILL)
}

func TestPtraceSingleStep(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child, kid := r.tracedStopped(p)
	pid := uint64(child)
	r.pt(p, ptSingleStep, pid, 0, 0)
	r.idle(kid)
	if f := r.nu.Thread(kid).Regs.RFLAGS; f&rflagsTF == 0 {
		t.Fatalf("SINGLESTEP left RFLAGS %#x: no TF", f)
	}
	rip := r.nu.Thread(kid).Regs.RIP
	r.nu.Inject(proc.Request{TID: kid, Nr: 0xFFFF0001, Args: [6]uint64{0, rip}}) // the #DB after one instruction
	if _, st := r.waitTrace(p, int(child), 0); st != sigTRAP<<8|0x7F {
		t.Fatalf("after a step: status %#x, want SIGTRAP", st)
	}
	if u := r.regsOf(p, int(child)); u[18]&rflagsTF != 0 {
		t.Errorf("GETREGS shows the tracer's TF: eflags %#x", u[18])
	}
	r.pt(p, ptSingleStep, pid, 0, 0)
	if v := r.await(kid); v != 0 { // the #DB fault is answered
		t.Errorf("the #DB answered %d", v)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 39}) // a step onto SYSCALL
	if _, st := r.waitTrace(p, int(child), 0); st != sigTRAP<<8|0x7F {
		t.Fatalf("a step over getpid: status %#x, want SIGTRAP where it returns", st)
	}
	if u := r.regsOf(p, int(child)); u[10] != pid {
		t.Errorf("the stop after the call shows rax %d, want getpid's %d", u[10], pid)
	}
	r.pt(p, ptCont, pid, 0, 0)
	if v := r.await(kid); v != int64(child) {
		t.Errorf("getpid answered %d", v)
	}
	if f := r.nu.Thread(kid).Regs.RFLAGS; f&rflagsTF != 0 {
		t.Errorf("CONT left the tracer's TF: RFLAGS %#x", f)
	}
	r.sys.Kill(child, sigKILL)
}
