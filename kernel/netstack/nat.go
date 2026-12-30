package netstack

// nat.go - NAT for the jails' bridge (W39-S07), on gVisor's own iptables:
// masquerade (a subnet's packets leaving by an interface take that
// interface's address) and port forwards (a TCP port of the stack's
// addresses sent to an address and port behind the bridge), as one IPv4
// NAT table built whole on every change; forwarding is switched on with
// the first rule. Never touches the filter or mangle tables.
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S07).

import (
	"net/netip"
	"strings"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// Masquerade is a subnet whose packets leaving by Out take Out's address.
type Masquerade struct {
	Subnet netip.Prefix
	Out    string
}

// Forward sends TCP port Port of the stack to To:ToPort.
type Forward struct {
	Port   uint16
	To     netip.Addr
	ToPort uint16
}

// NAT is a stack's whole NAT configuration.
type NAT struct {
	Masq     []Masquerade
	Forwards []Forward
}

// tcpDport matches TCP packets to one destination port of one of the
// stack's own addresses (BUG-0325: a jail's connections to that port
// anywhere went to the forward).
type tcpDport struct {
	st   *stack.Stack
	port uint16
}

func (m tcpDport) Match(_ stack.Hook, pkt *stack.PacketBuffer, _, _ string) (bool, bool) {
	ip := header.IPv4(pkt.NetworkHeader().Slice())
	if len(ip) < header.IPv4MinimumSize || m.st.CheckLocalAddress(0, ipv4.ProtocolNumber, ip.DestinationAddress()) == 0 {
		return false, false
	}
	th := pkt.TransportHeader().Slice()
	if len(th) < header.TCPMinimumSize {
		th = pkt.Data().AsRange().ToSlice()
	}
	if len(th) < header.TCPMinimumSize {
		return false, false
	}
	return header.TCP(th).DestinationPort() == m.port, false
}

// ApplyNAT makes n st's IPv4 NAT table.
func ApplyNAT(st *stack.Stack, n NAT) {
	accept := func() stack.Rule {
		return stack.Rule{Filter: stack.EmptyFilter4(), Target: &stack.AcceptTarget{NetworkProtocol: header.IPv4ProtocolNumber}}
	}
	var rules []stack.Rule
	var t stack.Table
	for i := range t.BuiltinChains {
		t.BuiltinChains[i], t.Underflows[i] = stack.HookUnset, stack.HookUnset
	}
	chain := func(h stack.Hook, extra []stack.Rule) {
		t.BuiltinChains[h] = len(rules)
		rules = append(rules, extra...)
		t.Underflows[h] = len(rules)
		rules = append(rules, accept())
	}
	var pre, post []stack.Rule
	for _, f := range n.Forwards {
		filter := stack.EmptyFilter4()
		filter.Protocol, filter.CheckProtocol = header.TCPProtocolNumber, true
		pre = append(pre, stack.Rule{Filter: filter, Matchers: []stack.Matcher{tcpDport{st, f.Port}},
			Target: &stack.DNATTarget{Addr: Addr(f.To), Port: f.ToPort, NetworkProtocol: ipv4.ProtocolNumber,
				ChangeAddress: true, ChangePort: true}})
	}
	for _, m := range n.Masq {
		filter := stack.EmptyFilter4()
		mm := m.Subnet.Masked()
		filter.Src = Addr(mm.Addr())
		var mask [4]byte
		for i := 0; i < mm.Bits(); i++ {
			mask[i/8] |= 0x80 >> (i % 8)
		}
		filter.SrcMask = tcpip.AddrFrom4(mask)
		filter.OutputInterface = m.Out
		filter.OutputInterfaceMask = strings.Repeat("\xff", len(m.Out))
		post = append(post, stack.Rule{Filter: filter, Target: &stack.MasqueradeTarget{NetworkProtocol: ipv4.ProtocolNumber}})
	}
	chain(stack.Prerouting, pre)
	chain(stack.Input, nil)
	chain(stack.Output, pre) // the stack's own connections to a forwarded port too
	chain(stack.Postrouting, post)
	rules = append(rules, stack.Rule{Filter: stack.EmptyFilter4(), Target: &stack.ErrorTarget{NetworkProtocol: header.IPv4ProtocolNumber}})
	t.Rules = rules
	st.IPTables().ReplaceTable(stack.NATID, t, false)
	if len(n.Masq)+len(n.Forwards) > 0 {
		st.SetForwardingDefaultAndAllNICs(ipv4.ProtocolNumber, true)
	}
}
