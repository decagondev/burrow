package proc_test

// inetfilter_test.go - IP_MULTICAST_ALL 0 (inetfilter.go, W45-S04): once
// any socket has joined a group, gVisor delivers its datagrams to every
// socket on the port; a socket that set 0 gets them only for groups it
// joined, as Linux's, and one left at 1 gets them all.

import (
	"syscall"
	"testing"
)

func TestMulticastAllZeroFilters(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	g := [4]byte{239, 1, 2, 3}
	mreqn := append(g[:], 0, 0, 0, 0, 1, 0, 0, 0) // on lo
	set := func(s, level, name uint64, b []byte) int64 {
		r.put(p, scratch, b)
		return r.call(p, 54, s, level, name, scratch, uint64(len(b)))
	}
	udp := func(port uint16) uint64 {
		s := uint64(r.call(p, 41, afInet, 2, 0))
		set(s, 1, 15, []byte{1, 0, 0, 0}) // SO_REUSEPORT
		if e := r.call(p, 49, s, scratch+100, r.in4(p, scratch+100, [4]byte{}, port)); e != 0 {
			t.Fatalf("bind :%d = %d", port, e)
		}
		return s
	}
	other, filtered, open := udp(7400), udp(7400), udp(7400)
	if e := set(other, 0, 35, mreqn); e != 0 { // another socket's join puts lo in the group
		t.Fatalf("join = %d", e)
	}
	if e := set(filtered, 0, 49, []byte{0, 0, 0, 0}); e != 0 { // IP_MULTICAST_ALL 0
		t.Fatalf("IP_MULTICAST_ALL 0 = %d", e)
	}
	send := func() {
		tx := uint64(r.call(p, 41, afInet, 2, 0))
		r.put(p, scratch+300, []byte("hi"))
		if e := r.call(p, 44, tx, scratch+300, 2, 0, scratch+200, r.in4(p, scratch+200, g, 7400)); e != 2 {
			t.Fatalf("sendto = %d", e)
		}
	}
	recv := func(s uint64, flags uint64) int64 {
		return r.call(p, 45, s, scratch+400, 64, flags|0x40, 0, 0) // MSG_DONTWAIT
	}
	send()
	if n := recv(open, 0); n != 2 {
		t.Errorf("IP_MULTICAST_ALL 1, not joined: %d, want the datagram", n)
	}
	if n := recv(filtered, 2); n != -int64(syscall.EAGAIN) { // MSG_PEEK: consumed even so
		t.Errorf("IP_MULTICAST_ALL 0, not joined, peeked: %d, want EAGAIN", n)
	}
	if n := recv(filtered, 0); n != -int64(syscall.EAGAIN) {
		t.Errorf("IP_MULTICAST_ALL 0, not joined: %d, want EAGAIN", n)
	}
	if e := set(filtered, 0, 35, mreqn); e != 0 {
		t.Fatalf("its own join = %d", e)
	}
	send()
	if n := recv(filtered, 0); n != 2 {
		t.Errorf("IP_MULTICAST_ALL 0, joined: %d, want the datagram", n)
	}
}
