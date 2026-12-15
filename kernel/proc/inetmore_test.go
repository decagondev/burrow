package proc_test

// inetmore_test.go - the options Java reads back (inetmore.go, W45-S04):
// TCP keepalive times, path-MTU discovery, SO_INCOMING_NAPI_ID; and
// SO_PEERCRED of a Unix socket with no peer, which Linux reports as
// {0, -1, -1}, never root's ids.

import (
	"encoding/binary"
	"syscall"
	"testing"
)

func TestInetOptionsReadBack(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	set := func(s, level, name uint64, v uint32) int64 {
		r.put(p, scratch, binary.LittleEndian.AppendUint32(nil, v))
		return r.call(p, 54, s, level, name, scratch, 4)
	}
	tcp := uint64(r.call(p, 41, afInet6, sockStream, 0))
	for _, c := range []struct {
		what        string
		level, name uint64
		v           uint32
	}{
		{"TCP_KEEPIDLE", 6, 4, 30}, {"TCP_KEEPINTVL", 6, 5, 7}, {"TCP_KEEPCNT", 6, 6, 3},
		{"IP_MTU_DISCOVER", 0, 10, 2}, {"IPV6_MTU_DISCOVER", 41, 23, 0},
	} {
		if e := set(tcp, c.level, c.name, c.v); e != 0 {
			t.Errorf("set %s = %d", c.what, e)
		}
		if got := r.intOpt(p, tcp, c.level, c.name); got != c.v {
			t.Errorf("%s reads %d, want %d", c.what, got, c.v)
		}
	}
	if e := set(tcp, 0, 10, 6); e != -int64(syscall.EINVAL) {
		t.Errorf("IP_MTU_DISCOVER 6 = %d, want EINVAL", e)
	}
	udp := uint64(r.call(p, 41, afInet, 2, 0))
	if e := set(udp, 0, 10, 5); e != 0 { // IP_PMTUDISC_OMIT is taken
		t.Errorf("IP_MTU_DISCOVER OMIT = %d", e)
	}
	if got := r.intOpt(p, udp, 1, 56); got != 0 {
		t.Errorf("SO_INCOMING_NAPI_ID reads %d, want 0", got)
	}

	us := uint64(r.call(p, 41, 1, sockStream, 0))
	r.put(p, scratch+100, []byte{12, 0, 0, 0})
	if e := r.call(p, 55, us, 1, 17, scratch+110, scratch+100); e != 0 {
		t.Fatalf("SO_PEERCRED unconnected = %d", e)
	}
	b := read(p, scratch+110, 12)
	if pid, uid, gid := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:]), binary.LittleEndian.Uint32(b[8:]); pid != 0 || uid != ^uint32(0) || gid != ^uint32(0) {
		t.Errorf("SO_PEERCRED with no peer = {%d, %d, %d}, want {0, -1, -1}", pid, int32(uid), int32(gid))
	}
}

// BUG-0213: TCP_USER_TIMEOUT (FreeRDP sets it on every connection) was
// refused; Linux keeps it in milliseconds, refuses a negative value, and
// reads it back.
func TestTCPUserTimeoutBUG0213(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	set := func(s uint64, v uint32) int64 {
		r.put(p, scratch, binary.LittleEndian.AppendUint32(nil, v))
		return r.call(p, 54, s, 6, 18, scratch, 4)
	}
	tcp := uint64(r.call(p, 41, afInet, sockStream, 0))
	if e := set(tcp, 30000); e != 0 {
		t.Fatalf("set TCP_USER_TIMEOUT = %d", e)
	}
	if got := r.intOpt(p, tcp, 6, 18); got != 30000 {
		t.Errorf("TCP_USER_TIMEOUT reads %d, want 30000", got)
	}
	if e := set(tcp, ^uint32(0)); e != -int64(syscall.EINVAL) {
		t.Errorf("TCP_USER_TIMEOUT -1 = %d, want EINVAL", e)
	}
}
