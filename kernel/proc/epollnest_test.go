package proc_test

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

// BUG-0158: the JDK's virtual threads register sub-pollers' epoll files in a
// master epoll. An epoll goes into another (0, not EPERM), never into itself
// (EINVAL) nor round a loop (ELOOP); the outer one reports the inner as
// readable once the inner's item is ready, and a wait blocked on the outer
// wakes when it becomes so.
func TestBUG0158NestedEpoll(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	outer := r.call(p, 291, 0)
	inner := r.call(p, 291, 0)
	r.call(p, 22, scratch) // pipe: read 5, write 6
	evs := uint64(scratch + 1400)
	if e := r.epollCtl(p, inner, 1, 5, 0x1, 55); e != 0 {
		t.Fatalf("ADD the pipe to the inner epoll = %d", e)
	}
	if e := r.epollCtl(p, outer, 1, inner, 0x1, 99); e != 0 {
		t.Fatalf("ADD an epoll to an epoll = %d, want 0", e)
	}
	if e := r.epollCtl(p, outer, 1, outer, 0x1, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("ADD an epoll to itself = %d, want EINVAL", e)
	}
	if e := r.epollCtl(p, inner, 1, outer, 0x1, 0); e != -int64(syscall.ELOOP) {
		t.Errorf("ADD round a loop = %d, want ELOOP", e)
	}
	if n := r.call(p, 232, uint64(outer), evs, 8, 0); n != 0 {
		t.Errorf("outer wait with nothing ready = %d", n)
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 232, Args: [6]uint64{uint64(outer), evs, 8, ^uint64(0)}}) // blocks
	_, nt := r.spawnThread(p, scratch+0x800, 0, 0, 0)
	r.str(p, scratch+64, "x")
	r.callAs(nt, 1, 6, scratch+64, 1) // the inner's pipe becomes readable
	if n := r.await(p.TID()); n != 1 {
		t.Fatalf("blocked outer wait woke with %d, want 1", n)
	}
	if got := epollEvents(p, evs, 1); got[0] != [2]uint64{1, 99} {
		t.Errorf("outer reports %v, want the inner epoll readable (1, 99)", got)
	}
}
