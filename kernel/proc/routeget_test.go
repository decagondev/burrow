package proc_test

// routeget_test.go - RTM_GETROUTE for one address (W56-S05, routeget.go):
// `ip route get`, which wg-quick asks for the way to a tunnel's other end.

import "testing"

func TestRouteGetOneAddress(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := uint64(r.call(p, 41, afNetlink, 3, 0)) // SOCK_RAW, NETLINK_ROUTE
	get := func(ip [4]byte) []byte {
		req := make([]byte, 36)
		le.PutUint32(req, 36)
		le.PutUint16(req[4:], 26) // RTM_GETROUTE
		le.PutUint16(req[6:], 1)  // NLM_F_REQUEST, no dump
		le.PutUint32(req[8:], 9)  // seq
		req[16], req[17] = afInet, 32
		le.PutUint16(req[28:], 8) // RTA_DST
		le.PutUint16(req[30:], 1)
		copy(req[32:], ip[:])
		r.put(p, scratch, req)
		if n := r.call(p, 44, s, scratch, 36, 0, 0, 0); n != 36 {
			t.Fatalf("send = %d", n)
		}
		n := r.call(p, 45, s, scratch+100, 8192, 0x40, 0, 0)
		if n < 20 {
			t.Fatalf("recv = %d", n)
		}
		return read(p, scratch+100, int(n))
	}
	m := get(localhost)
	if typ := le.Uint16(m[4:]); typ != 24 || le.Uint32(m[8:]) != 9 { // RTM_NEWROUTE
		t.Fatalf("127.0.0.1: message type %d, seq %d", typ, le.Uint32(m[8:]))
	}
	if m[16] != afInet || m[17] != 32 || m[16+7] != 2 { // RTN_LOCAL
		t.Errorf("127.0.0.1: rtmsg % x, want a local /32", m[16:28])
	}
	m = get([4]byte{198, 51, 100, 7})
	if typ, e := le.Uint16(m[4:]), int32(le.Uint32(m[16:])); typ != 2 || e != -101 { // NLMSG_ERROR, ENETUNREACH
		t.Errorf("no route: type %d, error %d, want NLMSG_ERROR -101", typ, e)
	}
}
