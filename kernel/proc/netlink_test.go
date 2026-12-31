package proc_test

// netlink_test.go - W29-S04: AF_NETLINK's route dumps as musl's
// if_nameindex asks them (send, then recv with MSG_DONTWAIT), the
// interface ioctls if_nametoindex and if_indextoname use, and an
// unknown request's NLMSG_ERROR; W41-S09: no ack after a dump.

import (
	"encoding/binary"
	"syscall"
	"testing"
)

const afNetlink = 16

// nlMessages splits a datagram into (type, body) pairs.
func nlMessages(b []byte) (types []uint16, bodies [][]byte) {
	for len(b) >= 16 {
		l := int(binary.LittleEndian.Uint32(b))
		if l < 16 || l > len(b) {
			break
		}
		types = append(types, binary.LittleEndian.Uint16(b[4:]))
		bodies = append(bodies, b[16:l])
		b = b[min((l+3)&^3, len(b)):]
	}
	return types, bodies
}

// rtAttrs is a message's attributes after its fixed part of skip bytes.
func rtAttrs(body []byte, skip int) map[uint16][]byte {
	out := map[uint16][]byte{}
	for b := body[skip:]; len(b) >= 4; {
		l := int(binary.LittleEndian.Uint16(b))
		if l < 4 || l > len(b) {
			break
		}
		out[binary.LittleEndian.Uint16(b[2:])] = b[4:l]
		b = b[min((l+3)&^3, len(b)):]
	}
	return out
}

func TestNetlinkRouteDumps(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := r.call(p, 41, afNetlink, 3|0x80000, 0) // SOCK_RAW|SOCK_CLOEXEC, NETLINK_ROUTE
	if s < 0 {
		t.Fatalf("socket(AF_NETLINK) = %d", s)
	}
	flags := uint16(0x301) // NLM_F_DUMP|NLM_F_REQUEST
	dump := func(typ uint16, seq uint32) ([]uint16, [][]byte) {
		req := make([]byte, 20)
		binary.LittleEndian.PutUint32(req, 20)
		binary.LittleEndian.PutUint16(req[4:], typ)
		binary.LittleEndian.PutUint16(req[6:], flags)
		binary.LittleEndian.PutUint32(req[8:], seq)
		r.put(p, scratch, req)
		if n := r.call(p, 44, uint64(s), scratch, 20, 0, 0, 0); n != 20 {
			t.Fatalf("send = %d", n)
		}
		n := r.call(p, 45, uint64(s), scratch+100, 8192, 0x40, 0, 0) // MSG_DONTWAIT
		if n <= 0 {
			t.Fatalf("recv = %d", n)
		}
		return nlMessages(read(p, scratch+100, int(n)))
	}
	types, bodies := dump(18, 1) // RTM_GETLINK
	if len(types) < 2 || types[0] != 16 || types[len(types)-1] != 3 {
		t.Fatalf("RTM_GETLINK answered types %v, want RTM_NEWLINK... then NLMSG_DONE", types)
	}
	index := int32(binary.LittleEndian.Uint32(bodies[0][4:]))
	name := string(rtAttrs(bodies[0], 16)[3]) // IFLA_IFNAME
	if index != 1 || name != "lo\x00" {
		t.Errorf("first link: index %d name %q, want 1 \"lo\"", index, name)
	}
	types, bodies = dump(22, 2) // RTM_GETADDR
	found := false
	for i, typ := range types {
		if typ == 20 && bodies[i][0] == 2 { // RTM_NEWADDR, AF_INET
			found = string(rtAttrs(bodies[i], 8)[1]) == "\x7f\x00\x00\x01"
		}
	}
	if !found || types[len(types)-1] != 3 {
		t.Errorf("RTM_GETADDR: types %v, 127.0.0.1 found %v", types, found)
	}
	if n := r.call(p, 45, uint64(s), scratch+100, 8192, 0x40, 0, 0); n != -int64(syscall.EAGAIN) {
		t.Errorf("recv with nothing asked = %d, want EAGAIN", n)
	}
	// W41-S09: a dump that asks for an ack (pasta's) ends with NLMSG_DONE,
	// and nothing follows it, as on Linux
	flags = 0x305 // NLM_F_DUMP|NLM_F_ACK|NLM_F_REQUEST
	if types, _ = dump(18, 4); types[len(types)-1] != 3 {
		t.Errorf("RTM_GETLINK with NLM_F_ACK answered %v, want NLMSG_DONE last", types)
	}
	if n := r.call(p, 45, uint64(s), scratch+100, 8192, 0x40, 0, 0); n != -int64(syscall.EAGAIN) {
		t.Errorf("recv after an acked dump = %d, want EAGAIN (no ack after NLMSG_DONE)", n)
	}
	flags = 0x301
	// RTM_NEWLINK with no ifinfomsg: NLMSG_ERROR EINVAL (W39-S06 serves changes, netlinkset.go)
	types, bodies = dump(16, 3)
	if len(types) != 1 || types[0] != 2 || int32(binary.LittleEndian.Uint32(bodies[0])) != -int32(syscall.EINVAL) {
		t.Errorf("RTM_NEWLINK answered %v % x, want NLMSG_ERROR -EINVAL", types, bodies)
	}
}

// BUG-0338: Firefox's WebRTC asks for the addresses with NLM_F_ROOT alone,
// half of NLM_F_DUMP. Linux dumps for either half; Burrow answered with an
// error, and a call had no address to offer.
func TestBUG0338HalfADumpFlag(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := r.call(p, 41, afNetlink, 3|0x80000, 0)
	for _, flags := range []uint16{0x101, 0x201} { // NLM_F_ROOT, NLM_F_MATCH
		req := make([]byte, 24) // nlmsghdr and an empty ifaddrmsg
		binary.LittleEndian.PutUint32(req, 24)
		binary.LittleEndian.PutUint16(req[4:], 22) // RTM_GETADDR
		binary.LittleEndian.PutUint16(req[6:], flags)
		r.put(p, scratch, req)
		if n := r.call(p, 44, uint64(s), scratch, 24, 0, 0, 0); n != 24 {
			t.Fatalf("send = %d", n)
		}
		n := r.call(p, 45, uint64(s), scratch, 4096, 0x40, 0, 0)
		if n <= 0 {
			t.Fatalf("recv = %d", n)
		}
		if types, _ := nlMessages(read(p, scratch, int(n))); len(types) == 0 || types[0] != 20 { // RTM_NEWADDR
			t.Errorf("flags %#x: %v, want RTM_NEWADDR first", flags, types)
		}
	}
}

func TestInterfaceIoctls(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	u := uint64(r.call(p, 41, 1, 2, 0)) // musl asks an AF_UNIX datagram socket
	r.put(p, scratch, append([]byte("lo"), make([]byte, 22)...))
	if e := r.call(p, 16, u, 0x8933, scratch); e != 0 { // SIOCGIFINDEX
		t.Fatalf("SIOCGIFINDEX lo = %d", e)
	}
	if i := binary.LittleEndian.Uint32(read(p, scratch+16, 4)); i != 1 {
		t.Errorf("index of lo = %d, want 1", i)
	}
	r.put(p, scratch, append(make([]byte, 16), 1, 0, 0, 0))
	if e := r.call(p, 16, u, 0x8910, scratch); e != 0 || string(read(p, scratch, 3)) != "lo\x00" { // SIOCGIFNAME
		t.Errorf("SIOCGIFNAME 1 = %d, %q", e, read(p, scratch, 3))
	}
	r.put(p, scratch, append([]byte("nosuch0"), make([]byte, 17)...))
	if e := r.call(p, 16, u, 0x8933, scratch); e != -int64(syscall.ENODEV) {
		t.Errorf("SIOCGIFINDEX of no interface = %d, want ENODEV", e)
	}
}
