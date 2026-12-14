package proc_test

// dotnetnet_test.go - W48-S05: the socket calls dotnet/runtime's
// System.Net.Sockets tests found missing or wrong: SO_RCVTIMEO and
// SO_SNDTIMEO kept and applied (BUG-0207), IP_PKTINFO's control message,
// IP_TTL read back, TCP_FASTOPEN kept, connect(AF_UNSPEC) as TCP's
// abortive disconnect, a TCP connect to a broadcast or multicast address
// refused (BUG-0208), and IP_MULTICAST_IF's address checked (BUG-0209).

import (
	"encoding/binary"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

// timeval stages a struct timeval at va.
func (r *rig) timeval(p *proc.Process, va uint64, sec, usec int64) {
	r.put(p, va, append(le64(uint64(sec)), le64(uint64(usec))...))
}

func (r *rig) udpOn(p *proc.Process, port uint16) uint64 {
	r.t.Helper()
	u := uint64(r.call(p, 41, afInet, sockDgram, 0))
	if e := r.call(p, 49, u, scratch+3100, r.in4(p, scratch+3100, localhost, port)); e != 0 {
		r.t.Fatalf("bind = %d", e)
	}
	return u
}

func TestSocketTimeoutsBUG0207(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	u := r.udpOn(p, 7410)
	r.timeval(p, scratch+3000, 0, 50000)
	if e := r.call(p, 54, u, 1, 20, scratch+3000, 16); e != 0 { // SO_RCVTIMEO
		t.Fatalf("setsockopt(SO_RCVTIMEO) = %d", e)
	}
	start := time.Now()
	if n := r.call(p, 45, u, scratch, 64, 0, 0, 0); n != -int64(syscall.EAGAIN) {
		t.Errorf("recvfrom with nothing sent = %d, want EAGAIN", n)
	}
	if d := time.Since(start); d < 40*time.Millisecond || d > 5*time.Second {
		t.Errorf("recvfrom waited %v, want about 50 ms", d)
	}
	r.put(p, scratch+3300, []byte{16, 0, 0, 0})
	if e := r.call(p, 55, u, 1, 20, scratch+3310, scratch+3300); e != 0 {
		t.Fatalf("getsockopt(SO_RCVTIMEO) = %d", e)
	}
	if got := read(p, scratch+3310, 16); binary.LittleEndian.Uint64(got) != 0 || binary.LittleEndian.Uint64(got[8:]) != 50000 {
		t.Errorf("SO_RCVTIMEO = % x, want 0 s 50000 us", got)
	}
	r.timeval(p, scratch+3000, 0, 1000000)
	if e := r.call(p, 54, u, 1, 21, scratch+3000, 16); e != -int64(syscall.EDOM) {
		t.Errorf("SO_SNDTIMEO with tv_usec 1000000 = %d, want EDOM", e)
	}
	if e := r.call(p, 54, u, 1, 20, scratch+3000, 8); e != -int64(syscall.EINVAL) {
		t.Errorf("SO_RCVTIMEO with 8 bytes = %d, want EINVAL", e)
	}
	l := r.tcpListener(p, 7411)
	r.timeval(p, scratch+3000, 0, 30000)
	r.call(p, 54, l, 1, 20, scratch+3000, 16)
	if a := r.call(p, 43, l, 0, 0); a != -int64(syscall.EAGAIN) {
		t.Errorf("accept with SO_RCVTIMEO and no client = %d, want EAGAIN", a)
	}
}

func TestIPPktinfo(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	u := r.udpOn(p, 7420)
	r.put(p, scratch+3000, []byte{1, 0, 0, 0})
	if e := r.call(p, 54, u, 0, 8, scratch+3000, 4); e != 0 { // IP_PKTINFO
		t.Fatalf("setsockopt(IP_PKTINFO) = %d", e)
	}
	if v := r.intOpt(p, u, 0, 8); v != 1 {
		t.Errorf("IP_PKTINFO = %d, want 1", v)
	}
	v := uint64(r.call(p, 41, afInet, sockDgram, 0))
	r.str(p, scratch, "hello")
	if n := r.call(p, 44, v, scratch, 5, 0, scratch+3200, r.in4(p, scratch+3200, localhost, 7420)); n != 5 {
		t.Fatalf("sendto = %d", n)
	}
	r.msghdr(p, scratch+1200, 0, 0, scratch+100, 64, scratch+1400, 64)
	if n := r.call(p, 47, u, scratch+1200, 0); n != 5 {
		t.Fatalf("recvmsg = %d", n)
	}
	ctl := read(p, scratch+1400, int(binary.LittleEndian.Uint64(read(p, scratch+1240, 8))))
	if len(ctl) != 32 || binary.LittleEndian.Uint64(ctl) != 28 || binary.LittleEndian.Uint32(ctl[8:]) != 0 ||
		binary.LittleEndian.Uint32(ctl[12:]) != 8 || string(ctl[20:24]) != string(localhost[:]) || string(ctl[24:28]) != string(localhost[:]) {
		t.Errorf("control = % x, want one IP_PKTINFO naming 127.0.0.1", ctl)
	}
}

func TestInetMoreOptions(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := uint64(r.call(p, 41, afInet, sockStream, 0))
	if v := r.intOpt(p, s, 0, 2); v != 64 { // IP_TTL
		t.Errorf("IP_TTL = %d, want 64", v)
	}
	r.put(p, scratch+3000, []byte{10, 0, 0, 0})
	r.call(p, 54, s, 0, 2, scratch+3000, 4)
	if v := r.intOpt(p, s, 0, 2); v != 10 {
		t.Errorf("IP_TTL after setting 10 = %d", v)
	}
	r.put(p, scratch+3000, []byte{0, 0, 0, 0})
	if e := r.call(p, 54, s, 0, 2, scratch+3000, 4); e != -int64(syscall.EINVAL) {
		t.Errorf("IP_TTL 0 = %d, want EINVAL", e)
	}
	r.put(p, scratch+3000, []byte{5, 0, 0, 0})
	if e := r.call(p, 54, s, 6, 23, scratch+3000, 4); e != 0 || r.intOpt(p, s, 6, 23) != 5 { // TCP_FASTOPEN
		t.Errorf("TCP_FASTOPEN: set %d, read %d; want 0, 5", e, r.intOpt(p, s, 6, 23))
	}
	u := uint64(r.call(p, 41, afInet, sockDgram, 0))
	r.put(p, scratch+3000, []byte{0, 0, 122, 183})
	if e := r.call(p, 54, u, 0, 32, scratch+3000, 4); e != -int64(syscall.EADDRNOTAVAIL) { // BUG-0209
		t.Errorf("IP_MULTICAST_IF of no local address = %d, want EADDRNOTAVAIL", e)
	}
	r.put(p, scratch+3000, localhost[:])
	if e := r.call(p, 54, u, 0, 32, scratch+3000, 4); e != 0 {
		t.Errorf("IP_MULTICAST_IF 127.0.0.1 = %d", e)
	}
}

func TestTCPConnectToBroadcastBUG0208(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	for _, ip := range [][4]byte{{255, 255, 255, 255}, {224, 0, 0, 1}} {
		c := uint64(r.call(p, 41, afInet, sockStream, 0))
		if e := r.call(p, 42, c, scratch+3200, r.in4(p, scratch+3200, ip, 1234)); e != -int64(syscall.ENETUNREACH) {
			t.Errorf("connect to %v = %d, want ENETUNREACH", ip, e)
		}
	}
}

func TestTCPDisconnect(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	l := r.tcpListener(p, 7430)
	c := uint64(r.call(p, 41, afInet, sockStream, 0))
	if e := r.call(p, 42, c, scratch+3200, r.in4(p, scratch+3200, localhost, 7430)); e != 0 {
		t.Fatalf("connect = %d", e)
	}
	srv := uint64(r.call(p, 43, l, 0, 0))
	r.put(p, scratch+3400, make([]byte, 16)) // a sockaddr of family AF_UNSPEC
	if e := r.call(p, 42, c, scratch+3400, 16); e != 0 {
		t.Fatalf("connect(AF_UNSPEC) = %d", e)
	}
	if n := r.call(p, 45, srv, scratch, 64, 0, 0, 0); n != -int64(syscall.ECONNRESET) {
		t.Errorf("the peer's recvfrom = %d, want ECONNRESET", n)
	}
	if n := r.call(p, 45, c, scratch, 64, 0, 0, 0); n != -int64(syscall.ECONNABORTED) && n != 0 {
		t.Errorf("recvfrom after the disconnect = %d, want ECONNABORTED", n)
	}
	u := uint64(r.call(p, 41, afInet, sockStream, 0)) // not connected: left as it is
	if e := r.call(p, 42, u, scratch+3400, 16); e != 0 {
		t.Errorf("connect(AF_UNSPEC) of an unconnected socket = %d", e)
	}
}

// BUG-0210: connect(AF_UNSPEC) on a listening socket stops it, so an
// accept ends with EINVAL rather than waiting (.NET disposes a listener
// this way).
func TestDisconnectListenerBUG0210(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	l := r.tcpListener(p, 7460)
	r.put(p, scratch+3400, make([]byte, 16)) // a sockaddr of family AF_UNSPEC
	if e := r.call(p, 42, l, scratch+3400, 16); e != 0 {
		t.Fatalf("connect(AF_UNSPEC) on the listener = %d", e)
	}
	done := make(chan int64, 1)
	go func() { done <- r.call(p, 43, l, 0, 0) }()
	select {
	case e := <-done:
		if e != -int64(syscall.EINVAL) {
			t.Errorf("accept after the disconnect = %d, want EINVAL", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("accept after the disconnect waited")
	}
}

// W48-S05's second net run: IP_MULTICAST_IF by an ip_mreqn's index,
// IP_OPTIONS kept, IPV6_V6ONLY refused once bound, SO_REUSEPORT on a Unix
// socket.
func TestDotnetSocketOptions(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	u := r.udpOn(p, 7480)
	mreqn := make([]byte, 12)
	binary.LittleEndian.PutUint32(mreqn[8:], 31415)
	r.put(p, scratch+3000, mreqn)
	if e := r.call(p, 54, u, 0, 32, scratch+3000, 12); e != -int64(syscall.ENODEV) {
		t.Errorf("IP_MULTICAST_IF with index 31415 = %d, want ENODEV", e)
	}
	binary.LittleEndian.PutUint32(mreqn[8:], 1)
	r.put(p, scratch+3000, mreqn)
	if e := r.call(p, 54, u, 0, 32, scratch+3000, 12); e != 0 {
		t.Errorf("IP_MULTICAST_IF with index 1 = %d", e)
	}
	c := uint64(r.call(p, 41, afInet, sockStream, 0))
	r.put(p, scratch+3100, []byte{1, 0, 0, 0, 0, 0})
	if e := r.call(p, 54, c, 0, 4, scratch+3100, 6); e != 0 { // IP_OPTIONS
		t.Fatalf("setsockopt(IP_OPTIONS) = %d", e)
	}
	r.put(p, scratch+3200, []byte{40, 0, 0, 0})
	if e := r.call(p, 55, c, 0, 4, scratch+3210, scratch+3200); e != 0 || binary.LittleEndian.Uint32(read(p, scratch+3200, 4)) != 8 {
		t.Errorf("getsockopt(IP_OPTIONS) = %d, length %d, want 8 (padded)", e, binary.LittleEndian.Uint32(read(p, scratch+3200, 4)))
	}
	s6 := uint64(r.call(p, 41, 10, sockStream, 0))
	r.put(p, scratch+3300, []byte{0, 0, 0, 0})
	if e := r.call(p, 54, s6, 41, 26, scratch+3300, 4); e != 0 {
		t.Errorf("IPV6_V6ONLY before bind = %d", e)
	}
	if e := r.call(p, 49, s6, scratch+3400, r.in6(p, scratch+3400, [16]byte{}, 7481)); e != 0 {
		t.Fatalf("bind = %d", e)
	}
	r.put(p, scratch+3300, []byte{1, 0, 0, 0})
	if e := r.call(p, 54, s6, 41, 26, scratch+3300, 4); e != -int64(syscall.EINVAL) {
		t.Errorf("IPV6_V6ONLY after bind = %d, want EINVAL", e)
	}
	x := uint64(r.call(p, 41, 1, sockStream, 0))
	r.put(p, scratch+3500, []byte{4, 0, 0, 0})
	if e := r.call(p, 55, x, 1, 15, scratch+3510, scratch+3500); e != 0 {
		t.Errorf("getsockopt(SO_REUSEPORT) on a Unix socket = %d", e)
	}
}

// W48-S05: a bind to a specific IPv6 address makes the socket IPv6-only,
// as Linux's __inet6_bind; :: and a mapped address leave it dual.
func TestBindMakesV6Only(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	for i, c := range []struct {
		ip   [16]byte
		want uint32
	}{{[16]byte{15: 1}, 1}, {[16]byte{}, 0}, {[16]byte{10: 0xff, 11: 0xff, 12: 127, 15: 1}, 0}} {
		s := uint64(r.call(p, 41, 10, 2, 0)) // AF_INET6 datagram
		r.put(p, scratch+3300, []byte{0, 0, 0, 0})
		r.call(p, 54, s, 41, 26, scratch+3300, 4) // IPV6_V6ONLY 0
		if e := r.call(p, 49, s, scratch+3400, r.in6(p, scratch+3400, c.ip, uint16(7490+i))); e != 0 {
			t.Fatalf("bind %v = %d", c.ip, e)
		}
		if got := r.intOpt(p, s, 41, 26); got != c.want {
			t.Errorf("IPV6_V6ONLY after a bind to %v = %d, want %d", c.ip, got, c.want)
		}
	}
}
