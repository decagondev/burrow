package netstack

// veth_test.go - W39-S06: two stacks joined by a veth pair talk TCP; an
// end moved to a third stack carries the traffic there; Delete takes both
// ends away.

import (
	"io"
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// vwire gives end e the address p, its subnet's route, and brings it up.
func vwire(t *testing.T, s *Stack, e *VethEnd, p string) {
	t.Helper()
	if err := e.Attach(s.Stack); err != nil {
		t.Fatal(err)
	}
	_, nic := e.Stack()
	pp := netip.MustParsePrefix(p)
	if err := s.addAddress(nic, pp); err != nil {
		t.Fatal(err)
	}
	m := pp.Masked()
	s.AddRoute(tcpip.Route{Destination: tcpip.AddressWithPrefix{Address: Addr(m.Addr()), PrefixLen: m.Bits()}.Subnet(), NIC: nic})
	if err := s.EnableNIC(nic); err != nil {
		t.Fatal(err)
	}
}

func vecho(t *testing.T, server, client *Stack, ip string) {
	t.Helper()
	addr := tcpip.FullAddress{Addr: Addr(netip.MustParseAddr(ip)), Port: 7}
	l, err := gonet.ListenTCP(server.Stack, addr, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err == nil {
			io.Copy(c, c)
			c.Close()
		}
	}()
	c, err := gonet.DialTCP(client.Stack, addr, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatalf("dial %s: %v", ip, err)
	}
	defer c.Close()
	c.Write([]byte("ping"))
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("echo %q %v", b, err)
	}
}

func TestVethPair(t *testing.T) {
	a, _ := NewLoopback()
	b, _ := NewLoopback()
	c, _ := NewLoopback()
	defer a.Close()
	defer b.Close()
	defer c.Close()
	x, y := NewVeth("veth0", "veth1")
	vwire(t, a, x, "10.9.0.1/24")
	vwire(t, b, y, "10.9.0.2/24")
	vecho(t, b, a, "10.9.0.2")
	y.Detach() // moved to another namespace's stack
	if _, ok := b.NICInfo()[2]; ok {
		t.Errorf("the end is still b's")
	}
	vwire(t, c, y, "10.9.0.2/24")
	vecho(t, c, a, "10.9.0.2")
	x.Delete()
	if st, _ := y.Stack(); st != nil {
		t.Errorf("the peer outlived Delete")
	}
	var _ *stack.Stack = a.Stack
}
