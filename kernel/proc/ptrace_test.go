package proc_test

// ptrace_test.go - W35-S02: ptrace's attach, stops, registers and memory.
// PTRACE_TRACEME and execve's SIGTRAP stop; PTRACE_ATTACH's SIGSTOP stop of
// a computing process, its registers read and written (GETREGS, SETREGS,
// PEEKUSER, POKEUSER, GETFPREGS); signal-delivery stops, a signal
// suppressed and one passed on; SEIZE and INTERRUPT of a blocked call that
// runs again; NT_X86_XSTATE through the nucleus's AVX state; POKE into a
// page shared with the parent by fork; /proc/<pid>/mem and
// process_vm_readv; who may trace whom; the tracee's parent never sees its
// ptrace stops, and a tracer that is not the parent sees its exit.

import (
	"strconv"
	"testing"
	"time"

	"burrow/kernel/proc"
	"burrow/kernel/procfs"
)

const (
	ptTraceme, ptPeekData, ptPeekUser, ptPokeData, ptPokeUser, ptCont, ptKill = 0, 2, 3, 5, 6, 7, 8
	ptGetRegs, ptSetRegs, ptGetFPRegs, ptAttach, ptDetach                     = 12, 13, 14, 16, 17
	ptGetSiginfo, ptGetRegset, ptSetRegset, ptSeize, ptInterrupt              = 0x4202, 0x4204, 0x4205, 0x4206, 0x4207

	nrPtrace = 101
	wAll     = 0x40000000 // __WALL
	sigTRAP  = 5
	sigWINCH = 28
	regsVA   = scratch + 4096 // where a tracer stages registers and buffers
)

func (r *rig) pt(tracer *proc.Process, req, pid, addr, data uint64) int64 {
	r.t.Helper()
	return r.call(tracer, nrPtrace, req, pid, addr, data)
}

// waitTrace is the tracer's wait4(pid, &st, __WALL|options).
func (r *rig) waitTrace(tracer *proc.Process, pid int, options uint64) (int64, uint32) {
	r.t.Helper()
	return r.waitStatus(tracer, int64(pid), wAll|options)
}

// regsOf is PTRACE_GETREGS of pid: struct user_regs_struct.
func (r *rig) regsOf(tracer *proc.Process, pid int) [27]uint64 {
	r.t.Helper()
	if e := r.pt(tracer, ptGetRegs, uint64(pid), 0, regsVA); e != 0 {
		r.t.Fatalf("GETREGS = %d", e)
	}
	var u [27]uint64
	b := read(tracer, regsVA, 216)
	for i := range u {
		u[i] = le.Uint64(b[i*8:])
	}
	return u
}

// attached attaches tracer to target (computing) and waits for its SIGSTOP.
func (r *rig) attached(tracer, target *proc.Process) {
	r.t.Helper()
	if e := r.pt(tracer, ptAttach, uint64(target.PID), 0, 0); e != 0 {
		r.t.Fatalf("PTRACE_ATTACH = %d", e)
	}
	if got, st := r.waitTrace(tracer, target.PID, 0); got != int64(target.PID) || st != sigSTOP<<8|0x7F {
		r.t.Fatalf("tracer's wait4 = %d, status %#x, want %d stopped by SIGSTOP", got, st, target.PID)
	}
}

func TestPtraceTracemeExecStops(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.str(p, scratch+64, "/bin/prog") // the child inherits it
	child, kid := r.forkChild(p, p.TID())
	if e := r.callAs(kid, nrPtrace, ptTraceme); e != 0 {
		t.Fatalf("PTRACE_TRACEME = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 59, Args: [6]uint64{scratch + 64}})
	if got, st := r.waitStatus(p, child, wAll); got != child || st != sigTRAP<<8|0x7F {
		t.Fatalf("wait4 after the traced execve = %d, status %#x, want SIGTRAP stop", got, st)
	}
	select {
	case v := <-r.nu.Thread(kid).Replies:
		t.Fatalf("execve was answered (%d) while its SIGTRAP stop waits", v)
	case <-time.After(20 * time.Millisecond):
	}
	u := r.regsOf(p, int(child))
	if u[16] != 0x400200 || u[15] != 59 || u[17] != 0x33 {
		t.Errorf("after execve rip %#x orig_rax %d cs %#x, want the entry, 59, 0x33", u[16], u[15], u[17])
	}
	before := le.Uint64(read(p, 0x400100, 8))
	if e := r.pt(p, ptPokeData, uint64(child), 0x400100, 0x1122334455667788); e != 0 {
		t.Fatalf("POKEDATA into read-only text = %d", e)
	}
	if e := r.pt(p, ptPeekData, uint64(child), 0x400100, regsVA); e != 0 || le.Uint64(read(p, regsVA, 8)) != 0x1122334455667788 {
		t.Errorf("PEEKDATA = %d, %#x", e, le.Uint64(read(p, regsVA, 8)))
	}
	if got := le.Uint64(read(p, 0x400100, 8)); got != before {
		t.Errorf("the parent's own text changed: %#x", got)
	}
	if e := r.pt(p, ptPeekData, uint64(child), 0x10, regsVA); e != -5 {
		t.Errorf("PEEKDATA of nothing = %d, want -EIO", e)
	}
	if e := r.pt(p, ptCont, uint64(child), 0, 0); e != 0 {
		t.Fatalf("PTRACE_CONT = %d", e)
	}
	if v := r.await(kid); v != 0 {
		t.Errorf("execve's answer after CONT = %d", v)
	}
	if e := r.pt(p, ptGetRegs, uint64(child), 0, regsVA); e != -3 {
		t.Errorf("GETREGS of a running tracee = %d, want -ESRCH", e)
	}
	r.sys.Kill(child, sigKILL)
}

func TestPtraceAttachRegisters(t *testing.T) {
	r := newRig(t)
	tracer, target := r.spawn(), r.spawn()
	r.running(target) // rip 0x400250, rbx 7, rax 99, xmm0 has 0xAB
	r.attached(tracer, target)
	pid := uint64(target.PID)
	u := r.regsOf(tracer, target.PID)
	if u[5] != 7 || u[10] != 99 || u[16] != 0x400250 || int64(u[15]) != -1 || u[20] != 0x2B {
		t.Errorf("GETREGS rbx %d rax %d rip %#x orig %d ss %#x", u[5], u[10], u[16], int64(u[15]), u[20])
	}
	if e := r.pt(tracer, ptGetFPRegs, pid, 0, regsVA+512); e != 0 || read(tracer, regsVA+512+160, 1)[0] != 0xAB {
		t.Errorf("GETFPREGS = %d, xmm0's byte %#x", e, read(tracer, regsVA+512+160, 1)[0])
	}
	b := read(tracer, regsVA, 216)
	le.PutUint64(b[5*8:], 42)
	r.put(tracer, regsVA, b)
	if e := r.pt(tracer, ptSetRegs, pid, 0, regsVA); e != 0 {
		t.Fatalf("SETREGS = %d", e)
	}
	if e := r.pt(tracer, ptPeekUser, pid, 5*8, regsVA+1024); e != 0 || le.Uint64(read(tracer, regsVA+1024, 8)) != 42 {
		t.Errorf("PEEKUSER rbx = %d, %d", e, le.Uint64(read(tracer, regsVA+1024, 8)))
	}
	if e := r.pt(tracer, ptPokeUser, pid, 848+7*8, 1|2<<16); e != -22 { // W35-S06: armed, but no I/O breakpoints
		t.Errorf("POKEUSER of an I/O breakpoint in DR7 = %d, want -EINVAL", e)
	}
	if e := r.pt(tracer, ptPokeUser, pid, 848, 0x1234); e != 0 {
		t.Errorf("POKEUSER DR0 = %d", e)
	}
	if e := r.pt(tracer, ptCont, pid, 0, 0); e != 0 {
		t.Fatalf("CONT = %d", e)
	}
	r.waitFor(func() bool { return r.nu.Snapshot(target.TID()).Regs.RBX == 42 })
	if e := r.pt(tracer, ptAttach, pid, 0, 0); e != -1 {
		t.Errorf("a second ATTACH = %d, want -EPERM", e)
	}
	if e := r.pt(tracer, ptAttach, uint64(tracer.PID), 0, 0); e != -1 {
		t.Errorf("ATTACH to itself = %d, want -EPERM", e)
	}
	r.sys.Kill(int64(target.PID), sigKILL)
}

// Signals stop a tracee before delivery: suppressed, the handler never
// runs; passed on, it does; one ignored by default still stops it.
func TestPtraceSignalStops(t *testing.T) {
	r := newRig(t)
	tracer, target := r.spawn(), r.spawn()
	r.install(target, sigUSR1, 0)
	r.running(target)
	r.attached(tracer, target)
	pid := uint64(target.PID)
	r.pt(tracer, ptCont, pid, 0, 0)
	for _, pass := range []bool{false, true} {
		r.sys.Kill(int64(target.PID), sigUSR1)
		if got, st := r.waitTrace(tracer, target.PID, 0); got != int64(pid) || st != sigUSR1<<8|0x7F {
			t.Fatalf("wait4 = %d, %#x, want a SIGUSR1 stop", got, st)
		}
		r.put(tracer, regsVA, make([]byte, 128))
		if e := r.pt(tracer, ptGetSiginfo, pid, 0, regsVA); e != 0 || le.Uint32(read(tracer, regsVA, 4)) != sigUSR1 {
			t.Errorf("GETSIGINFO = %d, signo %d", e, le.Uint32(read(tracer, regsVA, 4)))
		}
		sig := uint64(0)
		if pass {
			sig = sigUSR1
		}
		r.pt(tracer, ptCont, pid, 0, sig)
		want := uint64(0x400250)
		if pass {
			want = handlerVA
		}
		r.waitFor(func() bool { return r.nu.Snapshot(target.TID()).Regs.RIP == want })
	}
	r.sys.Kill(int64(target.PID), sigWINCH) // ignored by default, but the tracer sees it
	if got, st := r.waitTrace(tracer, target.PID, 0); got != int64(pid) || st != sigWINCH<<8|0x7F {
		t.Fatalf("wait4 = %d, %#x, want a SIGWINCH stop", got, st)
	}
	if e := r.pt(tracer, ptDetach, pid, 0, 0); e != 0 {
		t.Fatalf("DETACH = %d", e)
	}
	r.sys.Kill(int64(target.PID), sigWINCH)
	if got, _ := r.waitTrace(tracer, target.PID, wNoHangF); got != -10 {
		t.Errorf("wait4 after DETACH = %d, want -ECHILD", got)
	}
	r.sys.Kill(int64(target.PID), sigKILL)
}

// PTRACE_SEIZE stops nothing; PTRACE_INTERRUPT stops a blocked read, which
// shows -ERESTARTSYS and runs again after CONT.
func TestPtraceSeizeInterruptRestarts(t *testing.T) {
	r := newRig(t)
	tracer, target := r.spawn(), r.spawn()
	r.call(target, 22, scratch) // pipe: 3 and 4
	r.nu.SetRegs(target.TID(), proc.FreshRegs(0x400262, proc.StackTop-0x1000))
	r.nu.Inject(proc.Request{TID: target.TID(), Nr: 0, Args: [6]uint64{3, scratch + 64, 10}})
	time.Sleep(10 * time.Millisecond)
	pid := uint64(target.PID)
	if e := r.pt(tracer, ptSeize, pid, 0, 0); e != 0 {
		t.Fatalf("SEIZE = %d", e)
	}
	if got, _ := r.waitTrace(tracer, target.PID, wNoHangF); got != 0 {
		t.Fatalf("SEIZE stopped it: wait4 = %d", got)
	}
	if e := r.pt(tracer, ptInterrupt, pid, 0, 0); e != 0 {
		t.Fatalf("INTERRUPT = %d", e)
	}
	if got, st := r.waitTrace(tracer, target.PID, 0); got != int64(pid) || st != (sigTRAP|0x80<<8)<<8|0x7F {
		t.Fatalf("wait4 = %d, %#x, want PTRACE_EVENT_STOP", got, st)
	}
	if u := r.regsOf(tracer, target.PID); int64(u[10]) != -512 || u[15] != 0 || u[16] != 0x400262 {
		t.Errorf("in the stop rax %d orig %d rip %#x, want -ERESTARTSYS, read, after the SYSCALL", int64(u[10]), u[15], u[16])
	}
	r.pt(tracer, ptCont, pid, 0, 0)
	if v := r.await(target.TID()); v != 0 {
		t.Errorf("answer after CONT = %d, want 0 (read again)", v)
	}
	if rip := r.nu.Snapshot(target.TID()).Regs.RIP; rip != 0x400260 {
		t.Errorf("rip %#x, want 0x400260", rip)
	}
	r.sys.Kill(int64(target.PID), sigKILL)
}

func TestPtraceXstateRegset(t *testing.T) {
	r := newRig(t)
	tracer, target := r.spawn(), r.spawn()
	r.running(target)
	var x [proc.XStateBytes]byte
	x[0], x[64] = 7, 0x5A // XSTATE_BV x87|SSE|AVX; ymm0's upper half
	r.nu.XState(target.TID(), &x, true)
	r.attached(tracer, target)
	pid := uint64(target.PID)
	iov := make([]byte, 16)
	le.PutUint64(iov, regsVA+1024)
	le.PutUint64(iov[8:], 1024)
	r.put(tracer, regsVA, iov)
	if e := r.pt(tracer, ptGetRegset, pid, 0x202, regsVA); e != 0 {
		t.Fatalf("GETREGSET NT_X86_XSTATE = %d", e)
	}
	area := read(tracer, regsVA+1024, 832)
	if n := le.Uint64(read(tracer, regsVA+8, 8)); n != 832 || le.Uint64(area[464:]) != 7 || area[576] != 0x5A || area[160] != 0xAB {
		t.Errorf("xstate: len %d xcr0 %d ymm0hi %#x xmm0 %#x", n, le.Uint64(area[464:]), area[576], area[160])
	}
	area[576] = 0x77
	r.put(tracer, regsVA+1024, area)
	if e := r.pt(tracer, ptSetRegset, pid, 0x202, regsVA); e != 0 {
		t.Fatalf("SETREGSET = %d", e)
	}
	r.nu.XState(target.TID(), &x, false)
	if x[64] != 0x77 {
		t.Errorf("the nucleus's AVX state %#x, want 0x77", x[64])
	}
	area[512] = 0xF // XSTATE_BV with a component the kernel does not keep
	r.put(tracer, regsVA+1024, area)
	if e := r.pt(tracer, ptSetRegset, pid, 0x202, regsVA); e != -22 {
		t.Errorf("SETREGSET with XSTATE_BV 0xF = %d, want -EINVAL", e)
	}
	le.PutUint64(iov[8:], 1024)
	r.put(tracer, regsVA, iov)
	if e := r.pt(tracer, ptGetRegset, pid, 1, regsVA); e != 0 || le.Uint64(read(tracer, regsVA+8, 8)) != 216 {
		t.Errorf("GETREGSET NT_PRSTATUS = %d, len %d", e, le.Uint64(read(tracer, regsVA+8, 8)))
	}
	r.sys.Kill(int64(target.PID), sigKILL)
}

// The parent never sees its child's ptrace stops; a tracer that is not
// the parent sees the exit.
func TestPtraceWaitsTracerAndParent(t *testing.T) {
	r := newRig(t)
	p, tracer := r.spawn(), r.spawn()
	child, _ := r.forkChild(p, tracer.TID())
	if e := r.pt(tracer, ptAttach, uint64(child), 0, 0); e != 0 {
		t.Fatalf("ATTACH = %d", e)
	}
	if got, _ := r.waitTrace(tracer, int(child), 0); got != child {
		t.Fatalf("tracer's wait4 = %d", got)
	}
	if got, _ := r.waitStatus(p, child, wUntraced|wNoHangF); got != 0 {
		t.Errorf("the parent saw its child's ptrace stop: %d", got)
	}
	if e := r.pt(tracer, ptKill, uint64(child), 0, 0); e != 0 {
		t.Fatalf("PTRACE_KILL = %d", e)
	}
	if got, st := r.waitStatus(p, child, 0); got != child || st != sigKILL {
		t.Errorf("parent's wait4 = %d, %#x", got, st)
	}
	if got, st := r.waitTrace(tracer, int(child), 0); got != child || st != sigKILL {
		t.Errorf("tracer's wait4 of the exit = %d, %#x", got, st)
	}
}

// Root may trace anyone; a user only its own dumpable processes.
func TestPtracePermissions(t *testing.T) {
	r := newRig(t)
	root := r.spawn()
	u1, u2 := r.user(1000), r.user(1000) // changed ids: not dumpable
	r.running(u2)
	if e := r.pt(u1, ptSeize, uint64(root.PID), 0, 0); e != -1 {
		t.Errorf("a user seizing root = %d, want -EPERM", e)
	}
	if e := r.pt(u1, ptSeize, uint64(u2.PID), 0, 0); e != -1 {
		t.Errorf("seizing a process whose ids changed = %d, want -EPERM", e)
	}
	if e := r.call(u2, 157, 3); e != 0 {
		t.Errorf("PR_GET_DUMPABLE = %d, want 0", e)
	}
	r.call(u2, 157, 4, 1) // PR_SET_DUMPABLE 1
	if e := r.pt(u1, ptSeize, uint64(u2.PID), 0, 0); e != 0 {
		t.Errorf("seizing a dumpable process of the same user = %d", e)
	}
	if e := r.pt(root, ptSeize, uint64(u1.PID), 0, 0); e != 0 {
		t.Errorf("root seizing a user = %d", e)
	}
}

// /proc/<pid>/mem and process_vm_readv read another process; writing mem
// changes it; a user may not open root's.
func TestProcMemAndProcessVM(t *testing.T) {
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	tracer, target := r.spawn(), r.spawn()
	r.put(target, scratch+8192, []byte("hello mem"))
	fd := r.call(tracer, 257, uint64(0xFFFFFFFFFFFFFF9C), r.str(tracer, scratch, "/proc/"+strconv.Itoa(target.PID)+"/mem"), 2)
	if fd < 0 {
		t.Fatalf("open mem = %d", fd)
	}
	if n := r.call(tracer, 17, uint64(fd), regsVA, 9, scratch+8192); n != 9 || string(read(tracer, regsVA, 9)) != "hello mem" {
		t.Errorf("pread mem = %d %q", n, read(tracer, regsVA, 9))
	}
	if n := r.call(tracer, 18, uint64(fd), r.str(tracer, regsVA, "HELLO"), 5, scratch+8192); n != 5 || string(read(target, scratch+8192, 9)) != "HELLO mem" {
		t.Errorf("pwrite mem = %d, target has %q", n, read(target, scratch+8192, 9))
	}
	if n := r.call(tracer, 17, uint64(fd), regsVA, 8, 0x10); n != -5 {
		t.Errorf("pread of nothing = %d, want -EIO", n)
	}
	iov := make([]byte, 32)
	le.PutUint64(iov, regsVA+512)
	le.PutUint64(iov[8:], 9)
	le.PutUint64(iov[16:], scratch+8192)
	le.PutUint64(iov[24:], 9)
	r.put(tracer, regsVA+256, iov)
	if n := r.call(tracer, 310, uint64(target.PID), regsVA+256, 1, regsVA+272, 1, 0); n != 9 || string(read(tracer, regsVA+512, 9)) != "HELLO mem" {
		t.Errorf("process_vm_readv = %d %q", n, read(tracer, regsVA+512, 9))
	}
	u := r.user(1000)
	if e := r.call(u, 257, uint64(0xFFFFFFFFFFFFFF9C), r.str(u, scratch, "/proc/"+strconv.Itoa(target.PID)+"/mem"), 0); e != -13 {
		t.Errorf("a user opening root's mem = %d, want -EACCES", e)
	}
	r.put(u, regsVA+256, iov)
	if e := r.call(u, 310, uint64(target.PID), regsVA+256, 1, regsVA+272, 1, 0); e != -1 {
		t.Errorf("a user's process_vm_readv of root = %d, want -EPERM", e)
	}
}

// BUG-0121: wait4 wrote only the status word's low 16 bits, so a caller's
// int kept whatever it held above them (and ptrace's event bits, 16-23,
// never arrived). Linux writes the whole int.
func TestBug0121WaitStatusWholeWord(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child, kid := r.forkChild(p, p.TID())
	r.nu.Inject(proc.Request{TID: kid, Nr: 231, Args: [6]uint64{3}}) // exit_group(3)
	r.put(p, scratch+300, []byte{0xFF, 0xFF, 0xFF, 0xFF})
	if got := r.call(p, 61, uint64(child), scratch+300, 0, 0); got != child {
		t.Fatalf("wait4 = %d", got)
	}
	if st := le.Uint32(read(p, scratch+300, 4)); st != 3<<8 {
		t.Errorf("status %#x, want 0x300 with the upper half cleared", st)
	}
}
