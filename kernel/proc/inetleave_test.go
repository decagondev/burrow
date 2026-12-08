package proc_test

// inetleave_test.go - a drop naming no interface drops the socket's join of
// the group wherever it is, as Linux's ip_mc_leave_group (inetgroups.go's
// joinedNIC, W45-S04). Java's DatagramSocketMulticasting and
// AdaptorMulticasting failed their leaves with EADDRNOTAVAIL when the
// route to the group named another interface than the join's.

import (
	"testing"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestLeaveNamingNoInterface(t *testing.T) {
	r := newRig(t)
	st, err := netstack.New(nil, netstack.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	const eth = 7 // a card the route to every group goes through
	if err := st.Stack.CreateNIC(eth, channel.New(64, 1500, "")); err != nil {
		t.Fatal(err)
	}
	addr := tcpip.AddrFrom4([4]byte{10, 0, 2, 15})
	st.Stack.AddProtocolAddress(eth, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber,
		AddressWithPrefix: addr.WithPrefix()}, stack.AddressProperties{})
	st.Stack.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, Gateway: tcpip.AddrFrom4([4]byte{10, 0, 2, 2}), NIC: eth})
	r.sys.SetNetwork(st.Stack)
	p := r.spawn()
	s := uint64(r.call(p, 41, afInet, 2, 0))
	set := func(name uint64, b []byte) int64 {
		r.put(p, scratch, b)
		return r.call(p, 54, s, 0, name, scratch, uint64(len(b)))
	}
	g := []byte{239, 1, 2, 3}
	if e := set(35, append(g, 0, 0, 0, 0, 1, 0, 0, 0)); e != 0 { // ip_mreqn: on lo
		t.Fatalf("join on lo = %d", e)
	}
	if e := set(36, append(g, 0, 0, 0, 0)); e != 0 { // ip_mreq naming nothing: the route says eth
		t.Errorf("leave naming no interface = %d, want 0", e)
	}
	if e := set(36, append(g, 0, 0, 0, 0)); e == 0 {
		t.Errorf("leave again = 0, want EADDRNOTAVAIL")
	}
}
