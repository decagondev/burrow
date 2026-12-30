package netstack

import (
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// TestBUG0296PortsAreNotReusedAtOnce: connections to one address, each closed
// by the other side first, which frees our port at once. The port was drawn
// at random each time, so now and then it was the last one again, before the
// peer had closed it: QEMU's network answered with a reset, and connect said
// "connection refused". Linux takes the ports in turn, from a secret start.
func TestBUG0296PortsAreNotReusedAtOnce(t *testing.T) {
	a, b := pair(t)
	ln, err := gonet.ListenTCP(b.Stack, tcpip.FullAddress{Port: 8000}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	const count = 2000 // drawn at random, some two would be the same all but always
	seen := map[string]int{}
	for i := range count {
		c, err := gonet.DialTCP(a.Stack, tcpip.FullAddress{Addr: Addr(netip.MustParseAddr("10.0.2.2")), Port: 8000}, ipv4.ProtocolNumber)
		if err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		c.Read(make([]byte, 1)) // the peer's end
		port := c.LocalAddr().String()
		c.Close()
		if before, ok := seen[port]; ok {
			t.Fatalf("connection %d has the port of connection %d, %s", i, before, port)
		}
		seen[port] = i
	}
}
