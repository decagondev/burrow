package proc_test

// bug0250_test.go - BUG-0250: pasta (rootless podman's network) crashed,
// taking a container's network with it, when epoll said EPOLLERR on a UDP
// socket with IP_RECVERR and then neither the error queue nor SO_ERROR held
// an error: an ordinary read had taken the ICMP error, and Burrow's error
// queue was always empty (BUG-0247). Firefox in the Alpine container lost
// its network at its second page (W52-S06). The queue is gVisor's now.

import (
	"syscall"
	"testing"
)

func TestBUG0250ErrQueue(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	u := uint64(r.call(p, 41, afInet, sockDgram, 0))
	r.put(p, scratch+3000, []byte{1, 0, 0, 0})
	if e := r.call(p, 54, u, 0, ipRecverr, scratch+3000, 4); e != 0 {
		t.Fatalf("setsockopt(IP_RECVERR) = %d", e)
	}
	if e := r.call(p, 42, u, scratch+3100, r.in4(p, scratch+3100, localhost, 7500)); e != 0 {
		t.Fatalf("connect to a closed port = %d", e)
	}
	r.str(p, scratch, "ping")
	if n := r.call(p, 44, u, scratch, 4, 0, 0, 0); n != 4 {
		t.Fatalf("send = %d", n)
	}
	r.put(p, scratch+3500, []byte{byte(u), 0, 0, 0, 1, 0, 0, 0}) // pollfd: POLLIN
	if n := r.call(p, 7, scratch+3500, 1, 2000); n != 1 || read(p, scratch+3506, 1)[0]&0x8 == 0 {
		t.Fatalf("poll = %d, revents %#x: want POLLERR", n, read(p, scratch+3506, 2))
	}
	// pasta's order: its read of the datagrams takes the error first
	if e := r.call(p, 45, u, scratch+100, 64, msgDontwait, 0, 0); e != -int64(syscall.ECONNREFUSED) {
		t.Errorf("recvfrom = %d, want ECONNREFUSED", e)
	}
	r.msghdr(p, scratch+1000, scratch+1200, 16, scratch+1300, 64, scratch+1400, 128)
	if n := r.call(p, 47, u, scratch+1000, msgErrqueue); n != 4 {
		t.Fatalf("recvmsg(MSG_ERRQUEUE) = %d, want the datagram's 4 bytes", n)
	}
	if got := string(read(p, scratch+1300, 4)); got != "ping" {
		t.Errorf("error queue payload %q", got)
	}
	if f := le.Uint32(read(p, scratch+1048, 4)); f&msgErrqueue == 0 {
		t.Errorf("msg_flags %#x lack MSG_ERRQUEUE", f)
	}
	if port := read(p, scratch+1202, 2); port[0] != 7500>>8 || port[1] != 7500&0xff {
		t.Errorf("msg_name's port % x, want the destination's 7500", port)
	}
	c := read(p, scratch+1400, 16+16+16)
	if lvl, typ := le.Uint32(c[8:]), le.Uint32(c[12:]); lvl != 0 || typ != ipRecverr {
		t.Fatalf("control message %d/%d, want IP_RECVERR", lvl, typ)
	}
	ee := c[16:]
	if le.Uint32(ee) != uint32(syscall.ECONNREFUSED) || ee[4] != 2 || ee[5] != 3 || ee[6] != 3 {
		t.Errorf("sock_extended_err % x: want ECONNREFUSED, ICMP, port unreachable", ee[:8])
	}
	if e := r.call(p, 47, u, scratch+1000, msgErrqueue); e != -int64(syscall.EAGAIN) {
		t.Errorf("a second recvmsg(MSG_ERRQUEUE) = %d, want EAGAIN", e)
	}
}

// TestBUG0250PeekNoIovec: how pasta reached its error path. It peeks at
// each datagram on a listening socket for the sender and IP_PKTINFO with
// MSG_PEEK and no iovec at all; Burrow said EFAULT (an empty iovec list at
// address 0), which pasta takes for a socket error.
func TestBUG0250PeekNoIovec(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	u := uint64(r.call(p, 41, afInet, sockDgram, 0))
	if e := r.call(p, 49, u, scratch+3100, r.in4(p, scratch+3100, localhost, 7600)); e != 0 {
		t.Fatalf("bind = %d", e)
	}
	r.put(p, scratch+3000, []byte{1, 0, 0, 0})
	r.call(p, 54, u, 0, 8, scratch+3000, 4) // IP_PKTINFO
	v := uint64(r.call(p, 41, afInet, sockDgram, 0))
	r.str(p, scratch, "hello")
	r.call(p, 44, v, scratch, 5, 0, scratch+3200, r.in4(p, scratch+3200, localhost, 7600))
	var h []byte
	for _, w := range []uint64{scratch + 1200, 16, 0, 0, scratch + 1400, 64, 0} { // no iovec
		h = append(h, le64(w)...)
	}
	r.put(p, scratch+1000, h)
	if n := r.call(p, 47, u, scratch+1000, msgPeek|msgDontwait); n != 0 {
		t.Fatalf("recvmsg(MSG_PEEK) with no iovec = %d, want 0", n)
	}
	if f := le.Uint32(read(p, scratch+1048, 4)); f&msgTrunc == 0 {
		t.Errorf("msg_flags %#x, want MSG_TRUNC", f)
	}
	if ip := read(p, scratch+1204, 4); string(ip) != string(localhost[:]) {
		t.Errorf("sender % x", ip)
	}
	if c := read(p, scratch+1400, 16); le.Uint64(read(p, scratch+1040, 8)) == 0 || le.Uint32(c[12:]) != 8 {
		t.Errorf("no IP_PKTINFO: control % x", c)
	}
	if n := r.call(p, 45, u, scratch+100, 16, msgDontwait, 0, 0); n != 5 {
		t.Errorf("the peeked datagram reads %d, want 5", n)
	}
}
