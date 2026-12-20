package proc_test

// bug0227_test.go - BUG-0227: a netlink socket's bind refused any port id
// but the caller's pid (EADDRINUSE). bubblewrap's --unshare-net binds its
// NETLINK_ROUTE socket to getpid() as its new pid namespace numbers it
// (2), to bring up the new network namespace's loopback, and matches the
// answers' nlmsg_pid against that; so every bwrap sandbox with its own
// network failed, glycin's too, which every GTK program in Alpine starts
// (W52-S04). Linux binds the id asked for, and answers to it.

import (
	"encoding/binary"
	"testing"
)

func TestBUG0227NetlinkBindsTheIDAskedFor(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := r.call(p, 41, afNetlink, 3, 0) // SOCK_RAW, NETLINK_ROUTE
	if s < 0 {
		t.Fatalf("socket(AF_NETLINK) = %d", s)
	}
	const port = 4242 // bwrap's pid in its pid namespace (2 there); not the caller's
	addr := make([]byte, 12)
	binary.LittleEndian.PutUint16(addr, afNetlink)
	binary.LittleEndian.PutUint32(addr[4:], port)
	r.put(p, scratch, addr)
	if n := r.call(p, 49, uint64(s), scratch, 12); n != 0 { // bind
		t.Fatalf("bind to port %d = %d, want 0", port, n)
	}
	req := make([]byte, 20)
	binary.LittleEndian.PutUint32(req, 20)
	binary.LittleEndian.PutUint16(req[4:], 18)    // RTM_GETLINK
	binary.LittleEndian.PutUint16(req[6:], 0x301) // NLM_F_DUMP|NLM_F_REQUEST
	binary.LittleEndian.PutUint32(req[8:], 7)     // seq
	binary.LittleEndian.PutUint32(req[12:], port)
	r.put(p, scratch, req)
	if n := r.call(p, 44, uint64(s), scratch, 20, 0, 0, 0); n != 20 {
		t.Fatalf("send = %d", n)
	}
	n := r.call(p, 45, uint64(s), scratch+100, 8192, 0x40, 0, 0)
	if n < 16 {
		t.Fatalf("recv = %d", n)
	}
	if got := binary.LittleEndian.Uint32(read(p, scratch+100, 16)[12:]); got != port {
		t.Errorf("the answer's nlmsg_pid = %d, want the bound port %d", got, port)
	}
}
