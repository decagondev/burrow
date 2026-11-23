// inetlinger_test.go - BUG-0088: SO_LINGER with a zero timeout resets a TCP
// connection at close, and a port below 1024 is root's to bind.
package proc_test

import (
	"syscall"
	"testing"
	"time"
)

func TestLingerZeroResetsBug0088(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	l := r.tcpListener(p, 7100)
	c := uint64(r.call(p, 41, afInet, sockStream, 0))
	if e := r.call(p, 42, c, scratch+3200, r.in4(p, scratch+3200, localhost, 7100)); e != 0 {
		t.Fatalf("connect = %d", e)
	}
	a := uint64(r.call(p, 43, l, 0, 0))
	r.put(p, scratch+3000, []byte{1, 0, 0, 0, 0, 0, 0, 0}) // struct linger {1, 0}
	if e := r.call(p, 54, c, 1, 13, scratch+3000, 4); e != -int64(syscall.EINVAL) {
		t.Errorf("SO_LINGER with 4 bytes = %d, want EINVAL", e)
	}
	if e := r.call(p, 54, c, 1, 13, scratch+3000, 8); e != 0 {
		t.Fatalf("SO_LINGER = %d", e)
	}
	r.put(p, scratch+3300, []byte{8, 0, 0, 0})
	if e := r.call(p, 55, c, 1, 13, scratch+3310, scratch+3300); e != 0 || le.Uint32(read(p, scratch+3310, 4)) != 1 ||
		le.Uint32(read(p, scratch+3300, 4)) != 8 {
		t.Errorf("getsockopt(SO_LINGER) = %d, % x", e, read(p, scratch+3310, 8))
	}
	r.call(p, nrClose, c)
	deadline := time.Now().Add(2 * time.Second)
	for {
		n := r.call(p, 0, a, scratch+100, 64)
		if n == -int64(syscall.ECONNRESET) {
			break
		}
		if n >= 0 && n != 0 || time.Now().After(deadline) {
			t.Fatalf("the peer's read after a zero linger close = %d, want ECONNRESET", n)
		}
		if n == 0 { // EOF: a FIN, not a reset
			t.Fatalf("the peer's read after a zero linger close = EOF, want ECONNRESET")
		}
	}
}

func TestPrivilegedPortBug0088(t *testing.T) {
	r := netRig(t)
	root := r.spawn()
	u := r.user(1000)
	for _, c := range []struct {
		who  string
		port uint16
		want int64
	}{
		{"user", 80, -int64(syscall.EACCES)},
		{"user", 1023, -int64(syscall.EACCES)},
		{"user", 1024, 0},
		{"user", 0, 0},
		{"root", 80, 0},
	} {
		p := u
		if c.who == "root" {
			p = root
		}
		s := uint64(r.call(p, 41, afInet, sockStream, 0))
		if e := r.call(p, 49, s, scratch+3100, r.in4(p, scratch+3100, localhost, c.port)); e != c.want {
			t.Errorf("%s binds port %d = %d, want %d", c.who, c.port, e, c.want)
		}
		r.call(p, nrClose, s)
	}
}
