package proc_test

// bug0247_test.go - BUG-0247: pasta (rootless podman's network) sets
// IP_RECVERR or IPV6_RECVERR on each UDP socket it relays a container's
// datagrams through, and gave up, taking the container's network with it,
// when Burrow answered ENOPROTOOPT: Firefox's first DNS lookup in an
// Alpine container ended the container's network (W52-S06). The options
// are kept and read back; with nothing queued MSG_ERRQUEUE reads EAGAIN, as
// Linux's (a queued error: bug0250_test.go).

import (
	"syscall"
	"testing"
)

const (
	ipRecverr   = 11
	ipv6Recverr = 25
	msgErrqueue = 0x2000
)

func TestBUG0247RecvErr(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	for _, c := range []struct {
		family      uint64
		level, name uint64
	}{{afInet, 0, ipRecverr}, {afInet6, 41, ipv6Recverr}, {afInet6, 0, ipRecverr}} {
		u := uint64(r.call(p, 41, c.family, sockDgram, 0))
		r.put(p, scratch+3000, []byte{1, 0, 0, 0})
		if e := r.call(p, 54, u, c.level, c.name, scratch+3000, 4); e != 0 {
			t.Fatalf("family %d: setsockopt(%d, %d, 1) = %d", c.family, c.level, c.name, e)
		}
		if v := r.intOpt(p, u, c.level, c.name); v != 1 {
			t.Errorf("family %d: option %d/%d reads %d, want 1", c.family, c.level, c.name, v)
		}
		if e := r.call(p, 45, u, scratch+3400, 64, msgErrqueue, 0, 0); e != -int64(syscall.EAGAIN) {
			t.Errorf("family %d: recvfrom(MSG_ERRQUEUE) = %d, want EAGAIN", c.family, e)
		}
		r.put(p, scratch+3000, []byte{0, 0, 0, 0})
		r.call(p, 54, u, c.level, c.name, scratch+3000, 4)
		if v := r.intOpt(p, u, c.level, c.name); v != 0 {
			t.Errorf("family %d: option %d/%d reads %d after clearing, want 0", c.family, c.level, c.name, v)
		}
	}
}
