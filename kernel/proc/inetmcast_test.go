// inetmcast_test.go - W31-S03: a UDP socket's multicast options, set and
// read back, with the errors Node's dgram tests expect (inetmcast.go).
package proc_test

import (
	"syscall"
	"testing"
)

const sockDgramT = 2

func TestMulticastOptions(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	set := func(fd, level, name uint64, b []byte) int64 {
		r.put(p, scratch+3000, b)
		return r.call(p, 54, fd, level, name, scratch+3000, uint64(len(b)))
	}
	u4 := uint64(r.call(p, 41, afInet, sockDgramT, 0))
	r.call(p, 49, u4, scratch+3100, r.in4(p, scratch+3100, [4]byte{}, 0))
	for _, c := range []struct {
		what       string
		name       uint64
		val        []byte
		want       int64
		readBack   uint32
		checkValue bool
	}{
		{"IP_MULTICAST_TTL 16", 33, []byte{16, 0, 0, 0}, 0, 16, true},
		{"IP_MULTICAST_TTL 1000", 33, []byte{0xe8, 3, 0, 0}, -int64(syscall.EINVAL), 16, true},
		{"IP_MULTICAST_TTL -1", 33, []byte{0xff, 0xff, 0xff, 0xff}, 0, 1, true},
		{"IP_MULTICAST_LOOP 0", 34, []byte{0, 0, 0, 0}, 0, 0, true},
		{"IP_MULTICAST_LOOP 16", 34, []byte{16, 0, 0, 0}, 0, 1, true},
		{"IP_MULTICAST_IF 0.0.0.0", 32, []byte{0, 0, 0, 0}, 0, 0, true},
		{"IP_MULTICAST_IF 127.0.0.1", 32, []byte{127, 0, 0, 1}, 0, 0x0100007f, true},
		{"IP_MULTICAST_IF 224.0.0.2", 32, []byte{224, 0, 0, 2}, -int64(syscall.EADDRNOTAVAIL), 0, false},
	} {
		if e := set(u4, 0, c.name, c.val); e != c.want {
			t.Errorf("%s = %d, want %d", c.what, e, c.want)
		}
		if got := r.intOpt(p, u4, 0, c.name); c.checkValue && got != c.readBack {
			t.Errorf("%s: getsockopt = %#x, want %#x", c.what, got, c.readBack)
		}
	}
	u6 := uint64(r.call(p, 41, afInet6, sockDgramT, 0))
	for _, c := range []struct {
		what string
		name uint64
		val  []byte
		want int64
	}{
		{"IPV6_MULTICAST_IF 0", 17, []byte{0, 0, 0, 0}, 0},
		{"IPV6_MULTICAST_IF 99", 17, []byte{99, 0, 0, 0}, -int64(syscall.ENODEV)},
		{"IPV6_MULTICAST_HOPS 5", 18, []byte{5, 0, 0, 0}, 0},
		{"IPV6_MULTICAST_HOPS 256", 18, []byte{0, 1, 0, 0}, -int64(syscall.EINVAL)},
		{"IPV6_MULTICAST_LOOP 0", 19, []byte{0, 0, 0, 0}, 0},
	} {
		if e := set(u6, 41, c.name, c.val); e != c.want {
			t.Errorf("%s = %d, want %d", c.what, e, c.want)
		}
	}
	if got := r.intOpt(p, u6, 41, 18); got != 5 {
		t.Errorf("IPV6_MULTICAST_HOPS read back %d, want 5", got)
	}
}
