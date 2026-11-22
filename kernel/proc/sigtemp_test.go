package proc_test

// sigtemp_test.go - BUG-0069: pselect6, ppoll and epoll_pwait wait with the
// signal mask they name. GNU make -j blocks SIGCHLD and waits in pselect6
// with it unblocked; with the mask ignored, its children's SIGCHLD stayed
// pending and the build hung.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

// blockUSR1 installs a handler for SIGUSR1 (with SA_RESTART, as make's),
// blocks it and makes one pending.
func (r *rig) blockUSR1(p *proc.Process) {
	r.install(p, sigUSR1, saRestart)
	set := make([]byte, 8)
	le.PutUint64(set, 1<<(sigUSR1-1))
	r.put(p, scratch+512, set)
	r.call(p, 14, 0, scratch+512, 0, 8) // SIG_BLOCK
	r.sys.Kill(int64(p.PID), sigUSR1)
}

func TestBug0069PselectMaskUnblocksPendingSignal(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 22, scratch) // pipe: 3 and 4, never ready to read
	r.blockUSR1(p)
	fds := make([]byte, 8)
	fds[0] = 1 << 3
	r.put(p, scratch+64, fds)
	arg := make([]byte, 24) // {sigset_t *, size}, then the empty set
	le.PutUint64(arg, scratch+96+16)
	le.PutUint64(arg[8:], 8)
	r.put(p, scratch+96, arg)
	regs := r.running(p)
	regs.RIP = 0x400262
	r.nu.SetRegs(p.TID(), regs)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 270, Args: [6]uint64{4, scratch + 64, 0, 0, 0, scratch + 96}})
	r.await(p.TID())
	h := r.nu.Snapshot(p.TID()).Regs
	if h.RIP != handlerVA {
		t.Fatalf("pselect6 with SIGUSR1 unblocked: rip %#x, want the handler", h.RIP)
	}
	uc := make([]byte, 304)
	p.Mem().CopyIn(h.RDX, uc)
	savedRIP, savedRAX, savedMask := le.Uint64(uc[40+16*8:]), le.Uint64(uc[40+13*8:]), le.Uint64(uc[296:])
	if int64(savedRAX) != -int64(syscall.EINTR) || savedRIP != 0x400262 {
		t.Errorf("saved rax %#x rip %#x, want -EINTR after the call (never restarted)", savedRAX, savedRIP)
	}
	if savedMask != 1<<(sigUSR1-1) {
		t.Errorf("the frame's mask %#x, want the one before the call", savedMask)
	}
}

func TestBug0069PpollReadyKeepsSignalPending(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 22, scratch) // pipe: 3 and 4
	r.blockUSR1(p)
	r.running(p)
	pfd := make([]byte, 16) // {fd 4, POLLOUT}, then the empty set
	le.PutUint32(pfd, 4)
	pfd[4] = 4
	r.put(p, scratch+64, pfd)
	if n := r.call(p, 271, scratch+64, 1, 0, scratch+72, 8); n != 1 {
		t.Fatalf("ppoll on a writable pipe = %d", n)
	}
	if r.nu.Snapshot(p.TID()).RIP == handlerVA {
		t.Error("a ready ppoll ran the handler of a signal its mask only unblocked")
	}
	r.call(p, 14, 0, 0, scratch+128, 8) // the mask now
	now := make([]byte, 8)
	p.Mem().CopyIn(scratch+128, now)
	if le.Uint64(now) != 1<<(sigUSR1-1) {
		t.Errorf("mask after ppoll %#x, want SIGUSR1 blocked again", le.Uint64(now))
	}
	r.call(p, 14, 1, scratch+512, 0, 8) // SIG_UNBLOCK: now it is delivered
	if r.nu.Snapshot(p.TID()).RIP != handlerVA {
		t.Error("the signal was lost")
	}
}
