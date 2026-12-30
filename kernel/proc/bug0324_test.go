package proc_test

// bug0324_test.go - BUG-0324 (W58-S08), the sockets: a TCP listener with a
// backlog of 0 or -1 takes connections, MSG_PEEK with MSG_WAITALL gives
// the bytes once, and shutdown ends the accept of an AF_UNIX listener.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestBUG0324BacklogAndPeek(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	last := p.TID()
	for i, backlog := range []uint64{0, ^uint64(0)} {
		l := r.tcpListener(p, uint16(7100+i))
		if e := r.call(p, 50, l, backlog); e != 0 {
			t.Fatalf("listen again with %d = %d", int64(backlog), e)
		}
		c := uint64(r.call(p, 41, afInet, sockStream, 0))
		if e := r.call(p, 42, c, scratch+3200, r.in4(p, scratch+3200, localhost, uint16(7100+i))); e != 0 {
			t.Fatalf("connect = %d", e)
		}
		s := uint64(r.call(p, 43, l, 0, 0))
		r.call(p, 1, c, r.str(p, scratch, "abcd"), 4)
		tid, _ := r.spawnThread(p, scratch+4000, 0, 0, 0)
		th := r.newestThread(last)
		last = th
		_ = tid
		r.nu.Inject(proc.Request{TID: th, Nr: 45, Args: [6]uint64{s, scratch + 64, 8, 0x102}}) // MSG_PEEK|MSG_WAITALL
		time.Sleep(20 * time.Millisecond)
		r.call(p, 1, c, r.str(p, scratch, "efgh"), 4)
		if n := r.await(th); n != 8 || string(read(p, scratch+64, 8)) != "abcdefgh" {
			t.Errorf("recv(MSG_PEEK|MSG_WAITALL) = %d %q, want 8 \"abcdefgh\"", n, read(p, scratch+64, 8))
		}
	}
}

func TestBUG0324ShutdownOfAUnixListener(t *testing.T) {
	r, p := permRig(t)
	l := uint64(r.call(p, 41, 1, sockStream, 0))
	name := append([]byte{1, 0}, "\x00burrow-0324"...)
	r.put(p, scratch, name)
	r.call(p, 49, l, scratch, uint64(len(name)))
	if e := r.call(p, 50, l, 4); e != 0 {
		t.Fatalf("listen = %d", e)
	}
	r.call(p, 57) // the child waits in accept
	kid := r.newestThread(p.TID())
	r.nu.Inject(proc.Request{TID: kid, Nr: 43, Args: [6]uint64{l}})
	time.Sleep(10 * time.Millisecond)
	if e := r.call(p, 48, l, 0); e != 0 {
		t.Fatalf("shutdown = %d", e)
	}
	if e := r.await(kid); e != -int64(syscall.EINVAL) {
		t.Errorf("the accept = %d, want EINVAL", e)
	}
}
