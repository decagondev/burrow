package proc

// procnet_test.go - W44-S04: /proc/net/if_inet6's lines as Linux writes
// them, scope by address, sorted by interface and address; W48-S05 the
// socket tables and dev.

import (
	"strings"
	"testing"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip"
)

func TestIfInet6(t *testing.T) {
	lo := []byte{15: 1}
	link := []byte{0: 0xFE, 1: 0x80, 15: 0x42}
	global := []byte{0: 0x20, 1: 0x01, 2: 0x0D, 3: 0xB8, 15: 7}
	got := ifInet6([]inet6Addr{
		{ip: global, index: 2, prefix: 64, name: "eth0"},
		{ip: link, index: 2, prefix: 64, name: "eth0"},
		{ip: lo, index: 1, prefix: 128, name: "lo"},
	})
	want := "00000000000000000000000000000001 01 80 10 80       lo\n" +
		"20010db8000000000000000000000007 02 40 00 80     eth0\n" +
		"fe800000000000000000000000000042 02 40 20 80     eth0\n"
	if got != want {
		t.Errorf("if_inet6 =\n%s\nwant\n%s", got, want)
	}
	if s := ipv6Scope([]byte{0: 0xFE, 1: 0xC0, 15: 1}); s != 0x40 {
		t.Errorf("fec0::1's scope = %#x, want site 0x40", s)
	}
}

// W48-S05: /proc/net/tcp and udp list a namespace's endpoints, addresses
// in Linux's word order, and dev names each interface.
func TestProcNetTables(t *testing.T) {
	ns, err := netstack.New(nil, netstack.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer ns.Close()
	st := ns.Stack
	lo := tcpip.AddrFrom4([4]byte{127, 0, 0, 1})
	l, e := newInetSock(st, afInet, sockStream, 0)
	if e < 0 {
		t.Fatal(e)
	}
	defer l.Close()
	if err := l.ep.Bind(tcpip.FullAddress{Addr: lo, Port: 0x1F90}); err != nil {
		t.Fatal(err)
	}
	if err := l.ep.Listen(8); err != nil {
		t.Fatal(err)
	}
	u, _ := newInetSock(st, afInet6, sockDgram, 0)
	defer u.Close()
	if err := u.ep.Bind(tcpip.FullAddress{Port: 0x1F91}); err != nil {
		t.Fatal(err)
	}
	tcpText := procNetTable(st, "tcp")
	if lines := strings.Split(tcpText, "\n"); len(lines) != 3 || !strings.HasPrefix(lines[0], "  sl  local_address rem_address   st ") ||
		!strings.HasPrefix(lines[1], "   0: 0100007F:1F90 00000000:0000 0A ") {
		t.Errorf("tcp =\n%s", tcpText)
	}
	if udp6 := procNetTable(st, "udp6"); !strings.Contains(udp6, "    0: 00000000000000000000000000000000:1F91 00000000000000000000000000000000:0000 07 ") {
		t.Errorf("udp6 =\n%s", udp6)
	}
	if udp := procNetTable(st, "udp"); strings.Count(udp, "\n") != 1 {
		t.Errorf("udp has lines for no IPv4 socket:\n%s", udp)
	}
	if dev := procNetTable(st, "dev"); !strings.Contains(dev, "    lo:") {
		t.Errorf("dev =\n%s", dev)
	}
}
