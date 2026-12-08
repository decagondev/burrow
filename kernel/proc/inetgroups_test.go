package proc_test

// inetgroups_test.go - multicast membership and the options kept per
// socket (inetgroups.go, W45-S04), SO_LINGER on a Unix socket and
// MAP_SHARED_VALIDATE with MAP_SYNC (mapsync.go).

import (
	"encoding/binary"
	"syscall"
	"testing"
)

func TestMulticastMembership(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	const nrSetsockopt = 54
	set := func(s, level, name uint64, b []byte) int64 {
		r.put(p, scratch, b)
		return r.call(p, nrSetsockopt, s, level, name, scratch, uint64(len(b)))
	}
	mreqn := func(group [4]byte, index uint32) []byte { // struct ip_mreqn
		b := append(group[:], 0, 0, 0, 0)
		return binary.LittleEndian.AppendUint32(b, index)
	}
	g := [4]byte{239, 1, 2, 3}
	for _, fam := range []uint64{afInet, afInet6} { // an AF_INET6 socket joins IPv4 groups too
		s := uint64(r.call(p, 41, fam, 2, 0))
		for _, c := range []struct {
			what string
			name uint64
			b    []byte
			want syscall.Errno
		}{
			{"join on lo by index", 35, mreqn(g, 1), 0},
			{"join again", 35, mreqn(g, 1), syscall.EADDRINUSE},
			{"leave", 36, mreqn(g, 1), 0},
			{"leave again", 36, mreqn(g, 1), syscall.EADDRNOTAVAIL},
			{"join by lo's address", 35, append(g[:], 127, 0, 0, 1), 0},
			{"a unicast group", 35, mreqn([4]byte{10, 0, 0, 1}, 1), syscall.EINVAL},
			{"source-specific", 39, make([]byte, 12), syscall.ENOPROTOOPT},
		} {
			if e := set(s, 0, c.name, c.b); e != -int64(c.want) {
				t.Errorf("family %d, %s: %d, want %v", fam, c.what, e, c.want)
			}
		}
		if e := r.call(p, 3, s); e != 0 { // close leaves the group still joined
			t.Errorf("close = %d", e)
		}
	}
	s := uint64(r.call(p, 41, afInet6, 2, 0))
	// ff02::1:1 has no route: Linux's ff00::/8 on every interface
	v6 := append([]byte{0xff, 0x02, 13: 1, 15: 1}, 0, 0, 0, 0) // ipv6_mreq, no interface
	if e := set(s, 41, 20, v6); e != 0 {
		t.Errorf("IPV6_ADD_MEMBERSHIP with no interface = %d", e)
	}
	to := append([]byte{10, 0, 0x1f, 0x90, 0, 0, 0, 0}, v6[:16]...) // sockaddr_in6, port 8080
	r.put(p, scratch+200, append(to, 0, 0, 0, 0))
	r.put(p, scratch+300, []byte("hi"))
	if e := r.call(p, 44, s, scratch+300, 2, 0, scratch+200, 28); e != 2 { // sendto
		t.Errorf("sendto ff02::1:1 with no interface = %d, want 2", e)
	}
	if e := set(s, 0, 1, []byte{0x08, 0, 0, 0}); e != 0 || r.intOpt(p, s, 0, 1) != 8 {
		t.Errorf("IP_TOS on an AF_INET6 socket: %d, reads %d", e, r.intOpt(p, s, 0, 1))
	}
	if r.intOpt(p, s, 0, 49) != 1 || set(s, 0, 49, []byte{0, 0, 0, 0}) != 0 || r.intOpt(p, s, 0, 49) != 0 {
		t.Error("IP_MULTICAST_ALL is not 1 by default or not kept")
	}
	if e := set(s, 0, 33, []byte{4, 0, 0, 0}); e != 0 || r.intOpt(p, s, 0, 33) != 4 { // IP_MULTICAST_TTL
		t.Errorf("IP_MULTICAST_TTL on an AF_INET6 socket: %d", e)
	}
	if e := set(s, 0, 33, []byte{200}); e != 0 || r.intOpt(p, s, 0, 33) != 200 { // a char, as Java passes it
		t.Errorf("IP_MULTICAST_TTL as one byte: %d, reads %d", e, r.intOpt(p, s, 0, 33))
	}
	if e := set(s, 0, 34, []byte{0}); e != 0 || r.intOpt(p, s, 0, 34) != 0 { // IP_MULTICAST_LOOP
		t.Errorf("IP_MULTICAST_LOOP as one byte: %d", e)
	}
	if e := set(s, 0, 33, nil); e != -int64(syscall.EINVAL) {
		t.Errorf("IP_MULTICAST_TTL with no bytes = %d, want EINVAL", e)
	}
	if e := set(s, 41, 29, []byte{0, 0, 0, 0}); e != 0 || r.intOpt(p, s, 41, 29) != 0 { // IPV6_MULTICAST_ALL
		t.Errorf("IPV6_MULTICAST_ALL: %d", e)
	}
	tcp := uint64(r.call(p, 41, afInet, sockStream, 0))
	if r.intOpt(p, tcp, 1, 10) != 0 || set(tcp, 1, 10, []byte{1, 0, 0, 0}) != 0 || r.intOpt(p, tcp, 1, 10) != 1 {
		t.Error("SO_OOBINLINE is not 0 by default or not kept")
	}
	for _, c := range []struct{ typ, v, want uint32 }{{2, 1234, 2468}, {2, 0, 2304}} {
		u := uint64(r.call(p, 41, afInet, uint64(c.typ), 0))
		set(u, 1, 8, binary.LittleEndian.AppendUint32(nil, c.v))
		if got := r.intOpt(p, u, 1, 8); got != c.want {
			t.Errorf("SO_RCVBUF %d reads %d, want %d (Linux's)", c.v, got, c.want)
		}
	}
	us := uint64(r.call(p, 41, 1, sockStream, 0)) // a Unix socket keeps SO_LINGER
	if e := set(us, 1, 13, []byte{1, 0, 0, 0, 10, 0, 0, 0}); e != 0 {
		t.Fatalf("SO_LINGER on a Unix socket = %d", e)
	}
	r.put(p, scratch+3300, []byte{8, 0, 0, 0})
	if e := r.call(p, 55, us, 1, 13, scratch+3310, scratch+3300); e != 0 || binary.LittleEndian.Uint32(read(p, scratch+3314, 4)) != 10 {
		t.Errorf("getsockopt(SO_LINGER) of a Unix socket = %d, %v", e, read(p, scratch+3310, 8))
	}
}

func TestMapSyncRefused(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/sync"), oRDWRCreat, 0o644))
	r.call(p, 77, fd, 4096)
	if e := r.call(p, 9, 0, 4096, protRW, 0x03|0x80000, fd, 0); e != -int64(syscall.EOPNOTSUPP) {
		t.Errorf("MAP_SHARED_VALIDATE|MAP_SYNC of a file = %d, want EOPNOTSUPP", e)
	}
	if va := r.call(p, 9, 0, 4096, protRW, mapSharedF|0x80000, fd, 0); va < 0 {
		t.Errorf("MAP_SHARED|MAP_SYNC = %d, want MAP_SYNC ignored", va)
	}
}
