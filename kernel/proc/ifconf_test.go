package proc_test

// ifconf_test.go - SIOCGIFCONF and the per-interface address ioctls
// (ifconf.go, W45-S04) as Linux answers them for lo.

import (
	"encoding/binary"
	"syscall"
	"testing"
)

func TestInterfaceAddressIoctls(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := uint64(r.call(p, 41, afInet, 2, 0)) // Java asks an AF_INET datagram socket
	ifc := func(lenBytes uint32, buf uint64) (int64, uint32) {
		b := binary.LittleEndian.AppendUint32(nil, lenBytes)
		b = binary.LittleEndian.AppendUint32(b, 0)
		b = binary.LittleEndian.AppendUint64(b, buf)
		r.put(p, scratch, b)
		e := r.call(p, 16, s, 0x8912, scratch) // SIOCGIFCONF
		return e, binary.LittleEndian.Uint32(read(p, scratch, 4))
	}
	if e, n := ifc(0, 0); e != 0 || n != 40 {
		t.Fatalf("SIOCGIFCONF with no buffer = %d, %d bytes; want 0, 40", e, n)
	}
	if e, n := ifc(400, scratch+100); e != 0 || n != 40 {
		t.Fatalf("SIOCGIFCONF = %d, %d bytes; want 0, 40", e, n)
	}
	got := read(p, scratch+100, 40)
	if string(got[:3]) != "lo\x00" || binary.LittleEndian.Uint16(got[16:]) != afInet || [4]byte(got[20:24]) != [4]byte{127, 0, 0, 1} {
		t.Errorf("SIOCGIFCONF's ifreq = %v, want lo at 127.0.0.1", got)
	}
	if e, n := ifc(39, scratch+100); e != 0 || n != 0 {
		t.Errorf("SIOCGIFCONF with room for none = %d, %d bytes; want 0, 0", e, n)
	}
	ask := func(req uint64, name string) ([]byte, int64) {
		r.put(p, scratch, append([]byte(name), make([]byte, 40-len(name))...))
		e := r.call(p, 16, s, req, scratch)
		return read(p, scratch+16, 24), e
	}
	for _, c := range []struct {
		req  uint64
		what string
		ip   [4]byte
	}{{0x8915, "SIOCGIFADDR", [4]byte{127, 0, 0, 1}}, {0x891b, "SIOCGIFNETMASK", [4]byte{255, 0, 0, 0}},
		{0x8919, "SIOCGIFBRDADDR", [4]byte{}}} {
		u, e := ask(c.req, "lo")
		if e != 0 || binary.LittleEndian.Uint16(u) != afInet || [4]byte(u[4:8]) != c.ip {
			t.Errorf("%s lo = %d, %v; want %v", c.what, e, u[:8], c.ip)
		}
	}
	if u, e := ask(0x8921, "lo"); e != 0 || binary.LittleEndian.Uint32(u) == 0 {
		t.Errorf("SIOCGIFMTU lo = %d, %d", e, binary.LittleEndian.Uint32(u))
	}
	if u, e := ask(0x8927, "lo"); e != 0 || binary.LittleEndian.Uint16(u) != 772 {
		t.Errorf("SIOCGIFHWADDR lo = %d, family %d; want ARPHRD_LOOPBACK", e, binary.LittleEndian.Uint16(u))
	}
	if _, e := ask(0x8915, "nosuch0"); e != -int64(syscall.ENODEV) {
		t.Errorf("SIOCGIFADDR of no interface = %d, want ENODEV", e)
	}
}
