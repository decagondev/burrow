package netstack

// bridge_test.go - W39-S07: two jails' stacks on a bridge in the root
// stack talk to each other and to the bridge's address; masquerade takes
// a jail's connection out of the root's outside link with the root's
// address; a forwarded port of the root reaches a jail.

import (
	"io"
	"net"
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// serve echoes on st at ip:port and reports each peer's address.
func serve(t *testing.T, st *Stack, ip string, port uint16) chan string {
	t.Helper()
	l, err := gonet.ListenTCP(st.Stack, tcpip.FullAddress{Addr: Addr(netip.MustParseAddr(ip)), Port: port}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	peers := make(chan string, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			peers <- c.RemoteAddr().(*net.TCPAddr).IP.String()
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return peers
}

func ping(t *testing.T, from *Stack, ip string, port uint16) {
	t.Helper()
	c, err := gonet.DialTCP(from.Stack, tcpip.FullAddress{Addr: Addr(netip.MustParseAddr(ip)), Port: port}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatalf("dial %s:%d: %v", ip, port, err)
	}
	defer c.Close()
	c.Write([]byte("hi"))
	b := make([]byte, 2)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "hi" {
		t.Fatalf("echo from %s:%d: %q %v", ip, port, b, err)
	}
}

// jail is a stack with an end at ip on br (default route via gw).
func jail(t *testing.T, br *Bridge, name, ip, gw string) *Stack {
	s, _ := NewLoopback()
	t.Cleanup(s.Close)
	in, out := NewVeth(name+"0", name+"1")
	vwire(t, s, in, ip)
	_, nic := in.Stack()
	s.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, Gateway: Addr(netip.MustParseAddr(gw)), NIC: nic})
	br.Enslave(out)
	return s
}

func TestBridgeAndNAT(t *testing.T) {
	root, _ := NewLoopback()
	outside, _ := NewLoopback()
	defer root.Close()
	defer outside.Close()
	br, err := NewBridge(root.Stack, "bridge0")
	if err != nil {
		t.Fatal(err)
	}
	_, bnic := br.NIC()
	root.addAddress(bnic, netip.MustParsePrefix("10.99.0.1/24"))
	root.AddRoute(tcpip.Route{Destination: tcpip.AddressWithPrefix{Address: Addr(netip.MustParseAddr("10.99.0.0")), PrefixLen: 24}.Subnet(), NIC: bnic})
	root.EnableNIC(bnic)
	ext, far := NewVeth("ext0", "far0")
	vwire(t, root, ext, "10.0.2.15/24")
	vwire(t, outside, far, "10.0.2.2/24")
	j := jail(t, br, "j", "10.99.0.2/24", "10.99.0.1")
	k := jail(t, br, "k", "10.99.0.3/24", "10.99.0.1")

	serve(t, k, "10.99.0.3", 7)
	ping(t, j, "10.99.0.3", 7) // jail to jail over the bridge
	serve(t, root, "10.99.0.1", 7)
	ping(t, j, "10.99.0.1", 7) // jail to the bridge's address

	ApplyNAT(root.Stack, NAT{Masq: []Masquerade{{Subnet: netip.MustParsePrefix("10.99.0.0/24"), Out: "ext0"}},
		Forwards: []Forward{{Port: 8080, To: netip.MustParseAddr("10.99.0.2"), ToPort: 80}}})
	peers := serve(t, outside, "10.0.2.2", 80)
	ping(t, j, "10.0.2.2", 80) // out through masquerade
	if got := <-peers; got != "10.0.2.15" {
		t.Errorf("the outside saw %s, want the root's 10.0.2.15", got)
	}
	inside := serve(t, j, "10.99.0.2", 80)
	ping(t, outside, "10.0.2.15", 8080) // a forwarded port into the jail
	if got := <-inside; got != "10.0.2.2" {
		t.Errorf("the jail saw %s, want the outside's 10.0.2.2", got)
	}
	// BUG-0325: the forward is for the root's own addresses, not for that
	// port of every address a jail connects to
	away := serve(t, outside, "10.0.2.2", 8080)
	ping(t, k, "10.0.2.2", 8080)
	select {
	case <-away:
	case got := <-inside:
		t.Errorf("a jail's connection to 10.0.2.2:8080 came to the forward's jail, from %s", got)
	}
}
