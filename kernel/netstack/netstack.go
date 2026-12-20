// Package netstack is Burrow's TCP/IP (W17-S02): gVisor's stack
// (gvisor.dev/gvisor/pkg/tcpip, vendored at a pinned version: IPv4, IPv6,
// ARP, ICMP, TCP, UDP) with a loopback interface and the cards drivers
// register (eth0, ...), each joined to it through gVisor's channel and
// ethernet link endpoints (cards.go; since W42-S02 any number, joined and
// left while the stack runs, their routes chosen by routes.go). Never
// touches a card's registers; the driver does (kernel/drivers/e1000).
// Docs: docs/04-plan/waves/WAVE-17-networking.md, ADR-0009,
// docs/04-plan/waves/WAVE-42-usb-tethering.md.
package netstack

import (
	"context"
	"fmt"
	"net/netip"
	"sync"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/link/loopback"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/raw"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"

	"burrow/kernel/netdev"
	"burrow/kernel/nfnl"
)

const (
	LoopbackNIC tcpip.NICID = 1
	EthNIC      tcpip.NICID = 2 // the first card's (New's eth0)
)

// Stack is the kernel's network.
type Stack struct {
	*stack.Stack
	mu        sync.Mutex
	cards     map[string]*card // by name (cards.go, W42-S02)
	installed []cardRoute      // the cards' routes in the table now (routes.go)
	listeners []func(Change)
	done      context.Context // closed by Close: ends the link watch
	quit      context.CancelFunc
}

// New makes a stack with loopback (127.0.0.1/8, ::1) and, if dev is not
// nil, eth0 on dev with cfg's address and routes.
func New(dev netdev.Device, cfg Config) (*Stack, error) {
	s := &Stack{cards: map[string]*card{}}
	s.done, s.quit = context.WithCancel(context.Background())
	s.Stack = stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol, arp.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6},
		HandleLocal:        true,
		RawFactory:         raw.EndpointFactory{}, // raw ICMP sockets: busybox ping (W17-S04)
	})
	nfnl.Attach(s.Stack) // an empty nftables, filled over NETLINK_NETFILTER (W41-S06)
	if err := s.loopback(); err != nil {
		return nil, err
	}
	s.SetRouteTable(loopbackRoutes())
	if dev != nil {
		if err := s.AddCard("eth0", dev, cfg); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Stack) loopback() error {
	if err := s.CreateNICWithOptions(LoopbackNIC, loopback.New(), stack.NICOptions{Name: "lo"}); err != nil {
		return fmt.Errorf("lo: %v", err)
	}
	for _, p := range loopbackAddrs {
		if err := s.addAddress(LoopbackNIC, p); err != nil {
			return err
		}
	}
	return nil
}

// loopbackAddrs are lo's: the initial namespace's from the start, a new
// one's when it is brought up (LoUp).
var loopbackAddrs = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8"), netip.MustParsePrefix("::1/128")}

// LoUp gives lo in st 127.0.0.1/8 and ::1 where it lacks them, as Linux's
// inetdev_event and addrconf do when a loopback device comes up
// (BUG-0228: a new namespace's lo starts without them).
func LoUp(st *stack.Stack) {
	have := map[tcpip.Address]bool{}
	for _, a := range st.AllAddresses()[LoopbackNIC] {
		have[a.AddressWithPrefix.Address] = true
	}
	for _, p := range loopbackAddrs {
		if !have[Addr(p.Addr())] {
			proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
			if p.Addr().Is6() {
				proto = ipv6.ProtocolNumber
			}
			st.AddProtocolAddress(LoopbackNIC, tcpip.ProtocolAddress{Protocol: proto,
				AddressWithPrefix: tcpip.AddressWithPrefix{Address: Addr(p.Addr()), PrefixLen: p.Bits()}}, stack.AddressProperties{})
		}
	}
}

func (s *Stack) addAddress(nic tcpip.NICID, p netip.Prefix) error {
	proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
	if p.Addr().Is6() {
		proto = ipv6.ProtocolNumber
	}
	pa := tcpip.ProtocolAddress{
		Protocol:          proto,
		AddressWithPrefix: tcpip.AddressWithPrefix{Address: Addr(p.Addr()), PrefixLen: p.Bits()},
	}
	if err := s.AddProtocolAddress(nic, pa, stack.AddressProperties{}); err != nil {
		return fmt.Errorf("address %v: %v", p, err)
	}
	return nil
}

// loopbackRoutes start the table; the cards' follow (routes.go).
func loopbackRoutes() []tcpip.Route {
	return []tcpip.Route{
		{Destination: subnetOf(netip.MustParsePrefix("127.0.0.0/8")), NIC: LoopbackNIC},
		{Destination: subnetOf(netip.MustParsePrefix("::1/128")), NIC: LoopbackNIC},
	}
}

func subnetOf(p netip.Prefix) tcpip.Subnet {
	return tcpip.AddressWithPrefix{Address: Addr(p.Addr()), PrefixLen: p.Bits()}.Subnet()
}

// Close stops every card's pumps and the link watch (host tests; a
// network namespace's end).
func (s *Stack) Close() {
	s.quit()
	s.mu.Lock()
	cards := s.cards
	s.cards = map[string]*card{}
	s.mu.Unlock()
	for _, c := range cards {
		c.leave()
	}
	nfnl.Forget(s.Stack) // W41-S06: its rules' kept expressions
	s.Stack.Close()
}

// Addr converts an address for gVisor.
func Addr(a netip.Addr) tcpip.Address { return tcpip.AddrFromSlice(a.AsSlice()) }
