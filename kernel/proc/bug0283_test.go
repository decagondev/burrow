package proc_test

// bug0283_test.go - W59-S01: a call that a signal woke runs again when no
// signal is left for its thread (another one took it), as on Linux; an
// EINTR that no wake-up caused stays the call's answer.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

// blockedRead has p's main thread wait in a read of an empty pipe.
func blockedRead(r *rig, p *proc.Process) {
	r.t.Helper()
	r.call(p, 22, scratch) // pipe: 3 and 4
	r.nu.SetRegs(p.TID(), proc.FreshRegs(0x400262, proc.StackTop-0x1000))
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 0, Args: [6]uint64{3, scratch + 64, 10}})
	time.Sleep(10 * time.Millisecond)
}

func TestBUG0283StolenSignalRunsTheCallAgain(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	blockedRead(r, p)
	p.WokenForNothing()
	if v := r.await(p.TID()); v != 0 {
		t.Errorf("the answer = %d, want 0 (read's number, to run again)", v)
	}
	if rip := r.nu.Snapshot(p.TID()).Regs.RIP; rip != 0x400260 {
		t.Errorf("rip %#x, want 0x400260 (the SYSCALL again)", rip)
	}
	r.call(p, 1, 4, scratch, 2) // and it waits as before: no EINTR is left over
	if n := r.call(p, 0, 3, scratch+64, 10); n != 2 {
		t.Errorf("the read run again = %d, want 2", n)
	}
}

func TestBUG0283StolenSignalWhileStopped(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	kid := p.TID()
	blockedRead(r, p)
	p.StopOnly()
	p.WokenForNothing()
	select {
	case v := <-r.nu.Thread(kid).Replies:
		t.Fatalf("a stopped thread was answered (%d)", v)
	case <-time.After(30 * time.Millisecond):
	}
	r.sys.Kill(int64(p.PID), sigCONT)
	if v, rip := r.await(kid), r.nu.Snapshot(kid).Regs.RIP; v != 0 || rip != 0x400260 {
		t.Errorf("after SIGCONT: answer %d rip %#x, want 0 and 0x400260", v, rip)
	}
}

func TestBUG0283OwnEINTRStays(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if v := r.call(p, 219); v != -int64(syscall.EINTR) { // restart_syscall
		t.Errorf("restart_syscall = %d, want EINTR", v)
	}
}
