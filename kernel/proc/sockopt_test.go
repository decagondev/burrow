package proc_test

// sockopt_test.go - W29-S03: a Unix socket keeps SO_REUSEADDR,
// SO_KEEPALIVE and SO_BROADCAST as set (socketserver sets SO_REUSEADDR on
// its Unix sockets); other levels are ENOPROTOOPT.

import (
	"syscall"
	"testing"
)

func TestUnixSocketKeepsGenericFlags(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 41, 1, sockStream, 0)) // socket(AF_UNIX, SOCK_STREAM)
	for _, name := range []uint64{2, 9, 6} {      // SO_REUSEADDR, SO_KEEPALIVE, SO_BROADCAST
		if v := r.intOpt(p, fd, 1, name); v != 0 {
			t.Errorf("option %d of a new socket = %d", name, v)
		}
		r.put(p, scratch+3000, []byte{1, 0, 0, 0})
		if e := r.call(p, 54, fd, 1, name, scratch+3000, 4); e != 0 {
			t.Errorf("setsockopt %d = %d", name, e)
		}
		if v := r.intOpt(p, fd, 1, name); v != 1 {
			t.Errorf("option %d after setting it = %d", name, v)
		}
	}
	r.put(p, scratch+3000, []byte{0, 0, 0, 0})
	r.call(p, 54, fd, 1, 2, scratch+3000, 4)
	if v := r.intOpt(p, fd, 1, 2); v != 0 {
		t.Errorf("SO_REUSEADDR after clearing it = %d", v)
	}
	if e := r.call(p, 54, fd, 6, 1, scratch+3000, 4); e != -int64(syscall.ENOPROTOOPT) {
		t.Errorf("TCP_NODELAY on a Unix socket = %d, want ENOPROTOOPT", e)
	}
}
