package proc_test

// bug0228_test.go - BUG-0228: a new network namespace's lo came up with
// 127.0.0.1/8 already on it, where Linux's starts down and empty and gets
// 127.0.0.1 and ::1 when it is brought up (inetdev_event's NETDEV_UP). So
// bubblewrap's --unshare-net, which adds 127.0.0.1/8 with NLM_F_EXCL and
// then sets lo up, got EEXIST and gave up, and glycin's sandbox with it
// (W52-S04: every GTK program in Alpine).

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"burrow/kernel/proc"
)

// nlChange sends one change request asking for an ack on netlink socket s
// and returns the ack's error (0 for success).
func nlChange(t *testing.T, r *rig, p *proc.Process, s int64, typ, flags uint16, body []byte) int32 {
	t.Helper()
	req := make([]byte, 16, 16+len(body))
	binary.LittleEndian.PutUint32(req, uint32(16+len(body)))
	binary.LittleEndian.PutUint16(req[4:], typ)
	binary.LittleEndian.PutUint16(req[6:], 0x5|flags) // NLM_F_REQUEST|NLM_F_ACK
	binary.LittleEndian.PutUint32(req[8:], 9)
	req = append(req, body...)
	r.put(p, scratch, req)
	if n := r.call(p, 44, uint64(s), scratch, uint64(len(req)), 0, 0, 0); n != int64(len(req)) {
		t.Fatalf("send = %d", n)
	}
	n := r.call(p, 45, uint64(s), scratch+200, 8192, 0x40, 0, 0)
	types, bodies := nlMessages(read(p, scratch+200, int(max(n, 0))))
	if len(types) != 1 || types[0] != 2 {
		t.Fatalf("answer types %v, want one NLMSG_ERROR (the ack)", types)
	}
	return int32(binary.LittleEndian.Uint32(bodies[0]))
}

// loAddrs is lo's addresses in p's namespace, from an RTM_GETADDR dump.
func loAddrs(t *testing.T, r *rig, p *proc.Process, s int64) []netip.Addr {
	t.Helper()
	req := make([]byte, 24)
	binary.LittleEndian.PutUint32(req, 24)
	binary.LittleEndian.PutUint16(req[4:], 22)    // RTM_GETADDR
	binary.LittleEndian.PutUint16(req[6:], 0x301) // NLM_F_DUMP|NLM_F_REQUEST
	r.put(p, scratch, req)
	r.call(p, 44, uint64(s), scratch, 24, 0, 0, 0)
	n := r.call(p, 45, uint64(s), scratch+200, 8192, 0x40, 0, 0)
	types, bodies := nlMessages(read(p, scratch+200, int(max(n, 0))))
	var out []netip.Addr
	for i, typ := range types {
		if typ == 20 && binary.LittleEndian.Uint32(bodies[i][4:]) == 1 { // RTM_NEWADDR on lo
			if a, ok := netip.AddrFromSlice(rtAttrs(bodies[i], 8)[1]); ok {
				out = append(out, a)
			}
		}
	}
	return out
}

func TestBUG0228NewNamespaceLoStartsEmpty(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	if e := r.call(p, nrUnshare, newNet); e != 0 {
		t.Fatalf("unshare(CLONE_NEWNET) = %d", e)
	}
	s := r.call(p, 41, afNetlink, 3, 0) // SOCK_RAW, NETLINK_ROUTE
	if s < 0 {
		t.Fatalf("socket(AF_NETLINK) = %d", s)
	}
	if a := loAddrs(t, r, p, s); len(a) != 0 {
		t.Fatalf("a new namespace's lo holds %v, want nothing until it is up", a)
	}
	// bwrap's loopback_setup: 127.0.0.1/8 on lo, NLM_F_CREATE|NLM_F_EXCL
	addr := []byte{2, 8, 0x80, 0xfe, 1, 0, 0, 0} // ifaddrmsg: AF_INET, /8, IFA_F_PERMANENT, host scope, lo
	for _, typ := range []uint16{2, 1} {         // IFA_LOCAL, IFA_ADDRESS
		a := make([]byte, 8)
		binary.LittleEndian.PutUint16(a, 8)
		binary.LittleEndian.PutUint16(a[2:], typ)
		copy(a[4:], []byte{127, 0, 0, 1})
		addr = append(addr, a...)
	}
	if e := nlChange(t, r, p, s, 20, 0x600, addr); e != 0 { // RTM_NEWADDR
		t.Fatalf("RTM_NEWADDR 127.0.0.1/8 on a new lo = %d, want 0", e)
	}
	// then lo up: ifinfomsg with IFF_UP in ifi_flags and ifi_change
	link := make([]byte, 16)
	binary.LittleEndian.PutUint32(link[4:], 1) // ifi_index: lo
	binary.LittleEndian.PutUint32(link[8:], 1) // IFF_UP
	binary.LittleEndian.PutUint32(link[12:], 1)
	if e := nlChange(t, r, p, s, 16, 0, link); e != 0 { // RTM_NEWLINK
		t.Fatalf("lo up = %d, want 0", e)
	}
	got := loAddrs(t, r, p, s)
	want := map[netip.Addr]bool{netip.MustParseAddr("127.0.0.1"): true, netip.MustParseAddr("::1"): true}
	if len(got) != 2 || !want[got[0]] || !want[got[1]] {
		t.Errorf("lo after it is up: %v, want 127.0.0.1 and ::1 once each", got)
	}
}
