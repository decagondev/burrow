package proc_test

// bug0225_test.go - BUG-0225: recv with MSG_TRUNC on a TCP socket discards
// the bytes without copying them, as Linux's tcp(7), so a NULL buffer is
// no fault. passt (pasta, rootless podman's network) drops the data its
// guest has acknowledged this way; Burrow copied out to address 0, passt
// took the EFAULT for a broken connection, and every download into a
// rootless container stopped about one socket buffer in.

import "testing"

func TestBUG0225TCPTruncDiscards(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	l := r.tcpListener(p, 7001)
	c := uint64(r.call(p, 41, afInet, sockStream, 0))
	if e := r.call(p, 42, c, scratch+3200, r.in4(p, scratch+3200, localhost, 7001)); e != 0 {
		t.Fatalf("connect = %d", e)
	}
	r.put(p, scratch+600, []byte{16, 0, 0, 0})
	a := uint64(r.call(p, 43, l, scratch+500, scratch+600))
	r.str(p, scratch, "abcdefghijkl")
	if n := r.call(p, 1, c, scratch, 12); n != 12 {
		t.Fatalf("write = %d", n)
	}
	const msgTrunc = 0x20
	if n := r.call(p, 45, a, 0, 4, msgTrunc, 0, 0); n != 4 { // recv(fd, NULL, 4, MSG_TRUNC)
		t.Fatalf("recvfrom(NULL, 4, MSG_TRUNC) = %d, want 4", n)
	}
	r.msghdr(p, scratch+800, 0, 0, 0, 3, 0, 0) // recvmsg with one iovec of 3 at address 0
	if n := r.call(p, 47, a, scratch+800, msgTrunc); n != 3 {
		t.Fatalf("recvmsg(NULL iovec of 3, MSG_TRUNC) = %d, want 3", n)
	}
	if n := r.call(p, 0, a, scratch+100, 64); n != 5 || string(read(p, scratch+100, 5)) != "hijkl" {
		t.Errorf("the rest = %d %q, want 5 \"hijkl\"", n, read(p, scratch+100, 5))
	}
}
