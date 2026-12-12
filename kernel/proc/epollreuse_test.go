package proc_test

// epollreuse_test.go - BUG-0200: an epoll item belongs to its open file, not
// to the descriptor number. .NET closes a connecting socket and gets the
// same number for the next one; epoll_ctl(ADD) said EEXIST for the closed
// socket's stale item, which .NET reports as "Unknown socket error".
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0200).

import (
	"syscall"
	"testing"
)

func TestBUG0200EpollAddReusedFD(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	ep := r.call(p, 291, 0)
	efd := r.call(p, 290, 0, 0x800) // EFD_NONBLOCK
	if r.epollCtl(p, ep, 1, efd, 0x1|1<<31, 1) != 0 {
		t.Fatal("first ADD")
	}
	r.call(p, 3, uint64(efd)) // close: no wait ran, so the item is still listed
	if e := r.epollCtl(p, ep, 3, efd, 0x1, 0); e != -int64(syscall.EBADF) {
		t.Errorf("MOD of the closed fd = %d, want EBADF", e)
	}
	again := r.call(p, 290, 0, 0x800)
	if again != efd {
		t.Fatalf("new eventfd is %d, want the reused %d", again, efd)
	}
	if e := r.epollCtl(p, ep, 3, again, 0x1, 0); e != -int64(syscall.ENOENT) {
		t.Errorf("MOD of the new file = %d, want ENOENT", e)
	}
	if e := r.epollCtl(p, ep, 2, again, 0, 0); e != -int64(syscall.ENOENT) {
		t.Errorf("DEL of the new file = %d, want ENOENT", e)
	}
	if e := r.epollCtl(p, ep, 1, again, 0x1|1<<31, 2); e != 0 {
		t.Fatalf("ADD of the new file on the reused fd = %d, want 0", e)
	}
	r.put64(p, again, 1)
	evs := uint64(scratch + 1400)
	if n := r.call(p, 232, uint64(ep), evs, 8, 0); n != 1 {
		t.Fatalf("epoll_wait = %d, want 1", n)
	} else if got := epollEvents(p, evs, n)[0]; got[1] != 2 {
		t.Errorf("event data = %d, want the new item's 2", got[1])
	}
	if e := r.epollCtl(p, ep, 1, again, 0x1, 3); e != -int64(syscall.EEXIST) {
		t.Errorf("second ADD of the new file = %d, want EEXIST", e)
	}
}
