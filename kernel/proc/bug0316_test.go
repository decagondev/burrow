package proc_test

// bug0316_test.go - setsockopt(IP_TOS) held the socket's lock while it asked
// for the TCP endpoint's, and a segment arriving held the endpoint's while
// it woke the socket's waiters under the socket's: each waited for the
// other, and with them every connection of the machine. dropbear sets
// IP_TOS after login, so an ssh session could stop them all.

import (
	"testing"
	"time"
)

func TestBUG0316OptionWhileDataArrives(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	l := r.tcpListener(p, 7016)
	c := uint64(r.call(p, 41, afInet, sockStream, 0))
	if e := r.call(p, 42, c, scratch+3200, r.in4(p, scratch+3200, localhost, 7016)); e != 0 {
		t.Fatalf("connect = %d", e)
	}
	a := uint64(r.call(p, 43, l, 0, 0))
	r.put(p, scratch+3000, []byte{0x48, 0, 0, 0})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 5000; i++ {
			r.call(p, 1, c, scratch, 1)
			for j := 0; j < 8; j++ {
				r.call(p, 54, a, 0, 1, scratch+3000, 4) // IPPROTO_IP, IP_TOS
			}
			r.call(p, 0, a, scratch+100, 1)
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		panic("setsockopt and an arriving segment wait for each other") // Fatal would close the stack, which waits for them too
	}
	if v := r.intOpt(p, a, 0, 1); v != 0x48 {
		t.Errorf("IP_TOS = %#x, want 0x48", v)
	}
}
