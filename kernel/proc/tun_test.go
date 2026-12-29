package proc_test

// tun_test.go - W56-S05: /dev/net/tun with IFF_VNET_HDR as wireguard-go
// uses it: the offloads it insists on are taken and UDP's refused, a write
// of nothing says whether the device is up, what is read has an empty
// header, and SIOCSIFMTU sets the device's MTU, for root only.

import (
	"bytes"
	"encoding/binary"
	"syscall"
	"testing"

	"burrow/kernel/fs/devfs"
	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestTunVnetHeader(t *testing.T) {
	r, v := vfsRig(t)
	st, err := netstack.New(nil, netstack.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	r.sys.SetNetwork(st.Stack)
	dev := devfs.New()
	dev.Register("net/tun", devfs.Null{}, 0o666)
	v.Mount("dev", dev, "devfs")
	p := r.spawn()
	r.put(p, scratch, []byte("/dev/net/tun\x00"))
	tun := r.call(p, 2, scratch, 2) // open, O_RDWR
	if tun < 0 {
		t.Fatalf("open /dev/net/tun = %d", tun)
	}
	fd := uint64(tun)
	sock := uint64(r.call(p, 41, afInet, 2, 0))
	ifreq := func(f, req uint64, value uint32) (int64, uint32) {
		b := make([]byte, 40)
		copy(b, "wg0")
		binary.LittleEndian.PutUint32(b[16:], value)
		r.put(p, scratch, b)
		return r.call(p, 16, f, req, scratch), binary.LittleEndian.Uint32(read(p, scratch+16, 4))
	}
	const flags = 0x5001 // IFF_TUN | IFF_NO_PI | IFF_VNET_HDR
	if e, _ := ifreq(fd, 0x400454ca, flags); e != 0 {
		t.Fatalf("TUNSETIFF = %d", e)
	}
	if e, got := ifreq(fd, 0x800454d2, 0); e != 0 || got&0xFFFF != flags {
		t.Errorf("TUNGETIFF = %d, flags %#x", e, got)
	}
	if e := r.call(p, 16, fd, 0x400454d0, 0x07); e != 0 { // CSUM, TSO4, TSO6
		t.Errorf("TUNSETOFFLOAD = %d", e)
	}
	if e := r.call(p, 16, fd, 0x400454d0, 0x67); e != -int64(syscall.EINVAL) { // and UDP's
		t.Errorf("TUNSETOFFLOAD with UDP's = %d, want EINVAL", e)
	}
	if e := r.call(p, 1, fd, 0, 0); e != -int64(syscall.EIO) {
		t.Errorf("a write of nothing while down = %d, want EIO", e)
	}
	if e, _ := ifreq(sock, 0x8922, 1420); e != 0 { // SIOCSIFMTU
		t.Errorf("SIOCSIFMTU = %d", e)
	}
	if e, got := ifreq(sock, 0x8921, 0); e != 0 || got != 1420 {
		t.Errorf("SIOCGIFMTU = %d, %d, want 1420", e, got)
	}
	if e, _ := ifreq(sock, 0x8922, 10); e != -int64(syscall.EINVAL) {
		t.Errorf("an MTU of 10 = %d, want EINVAL", e)
	}
	if e, _ := ifreq(sock, 0x8914, 1); e != 0 { // SIOCSIFFLAGS, IFF_UP
		t.Fatalf("SIOCSIFFLAGS = %d", e)
	}
	if e := r.call(p, 1, fd, 0, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("a write of nothing while up = %d, want EINVAL", e)
	}
	for id, info := range st.NICInfo() { // a packet from the stack
		if info.Name == "wg0" {
			local := tcpip.AddrFrom4([4]byte{10, 8, 0, 2}).WithPrefix()
			st.AddProtocolAddress(id, tcpip.ProtocolAddress{Protocol: 0x0800, AddressWithPrefix: local}, stack.AddressProperties{})
			st.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, NIC: id})
		}
	}
	r.put(p, scratch+200, []byte("hello"))
	if n := r.call(p, 44, sock, scratch+200, 5, 0, scratch, r.in4(p, scratch, [4]byte{10, 9, 0, 1}, 9)); n != 5 {
		t.Fatalf("sendto = %d", n)
	}
	if n := r.call(p, 0, fd, scratch, 2000); n != 10+20+8+5 {
		t.Errorf("read = %d", n)
	} else if b := read(p, scratch, 43); !bytes.Equal(b[:10], make([]byte, 10)) || b[10] != 0x45 || string(b[38:]) != "hello" {
		t.Errorf("the packet read is % x", b)
	}
	if e := r.call(p, 105, 1000); e != 0 { // setuid
		t.Fatalf("setuid = %d", e)
	}
	if e, _ := ifreq(sock, 0x8922, 1400); e != -int64(syscall.EPERM) {
		t.Errorf("SIOCSIFMTU by a user = %d, want EPERM", e)
	}
}
