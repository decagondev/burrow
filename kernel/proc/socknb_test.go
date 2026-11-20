package proc_test

// socknb_test.go - BUG-0049: write(2) on a stream socket with O_NONBLOCK
// writes what fits and returns at once (EAGAIN when nothing fits), as
// send(MSG_DONTWAIT) did; before, it waited for room for the rest, which
// hung asyncio's sock_sendfile.

import (
	"syscall"
	"testing"
)

func TestBug0049NonblockingSocketWrite(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fds := uint64(scratch)
	if e := r.call(p, 53, 1, 1|0o4000, 0, fds); e != 0 { // socketpair(AF_UNIX, SOCK_STREAM|SOCK_NONBLOCK)
		t.Fatalf("socketpair = %d", e)
	}
	a := uint64(le.Uint32(read(p, fds, 4)))
	buf := uint64(r.call(p, 9, 0, 4<<20, 3, 0x22, ^uint64(0), 0)) // mmap
	n := r.call(p, 1, a, buf, 4<<20)
	if n <= 0 || n >= 4<<20 {
		t.Fatalf("a 4 MiB write to a non-blocking socket = %d, want what fits", n)
	}
	if e := r.call(p, 1, a, buf, 4<<20); e != -int64(syscall.EAGAIN) {
		t.Errorf("a write to a full non-blocking socket = %d, want EAGAIN", e)
	}
}
