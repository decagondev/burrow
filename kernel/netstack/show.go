package netstack

import (
	"fmt"
	"io"
	"sort"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"

	"burrow/kernel/netdev"
)

// Show writes what the console's `net` command prints: each interface with
// its addresses and counters, the routes, and each card's lease, link and
// own counters.
func (s *Stack) Show(w io.Writer) {
	infos := s.NICInfo()
	ids := make([]int, 0, len(infos))
	for id := range infos {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	for _, id := range ids {
		info := infos[tcpip.NICID(id)]
		fmt.Fprintf(w, "%s: mtu %d", info.Name, info.MTU)
		if len(info.LinkAddress) == 6 {
			fmt.Fprintf(w, " ether %v", info.LinkAddress)
		}
		fmt.Fprintln(w)
		for _, a := range info.ProtocolAddresses {
			fmt.Fprintf(w, "    inet %v\n", a.AddressWithPrefix)
		}
		st := info.Stats
		fmt.Fprintf(w, "    rx %d packets %d bytes, tx %d packets %d bytes\n",
			st.Rx.Packets.Value(), st.Rx.Bytes.Value(), st.Tx.Packets.Value(), st.Tx.Bytes.Value())
	}
	for _, r := range s.GetRouteTable() {
		via := "direct"
		if r.Gateway.Len() > 0 {
			via = "via " + r.Gateway.String()
		}
		fmt.Fprintf(w, "route %v %s dev %s", r.Destination, via, infos[r.NIC].Name)
		if m := s.RouteMetric(r); m > 0 {
			fmt.Fprintf(w, " metric %d", m)
		}
		fmt.Fprintln(w)
	}
	for _, c := range s.Cards() { // W42-S02: every card, its link, lease and counters
		if c.Lease != nil {
			if l, got, ok := s.leaseOf(c.Name); ok {
				left := time.Until(got.Add(l.Renew)).Round(time.Second)
				fmt.Fprintf(w, "dhcp: %v from %v, lease %v, renew in %v (%s)\n", l.Addr, l.Server, l.Time, left, c.Name)
			}
		}
		link := "down"
		if c.LinkUp {
			link = "up"
		}
		n := c.Dev.Stats()
		fmt.Fprintf(w, "card: rx %d frames (%d dropped), tx %d frames (%d busy) (%s, link %s, metric %d", n.RxFrames, n.RxDropped, n.TxFrames, n.TxBusy, c.Name, link, c.Metric)
		if bus := netdev.BusOf(c.Dev); bus != "" {
			fmt.Fprintf(w, ", %s", bus)
		}
		fmt.Fprintln(w, ")")
	}
	ip := s.Stats().IP
	fmt.Fprintf(w, "ip: %d received, %d delivered, %d sent, %d malformed\n", ip.PacketsReceived.Value(),
		ip.PacketsDelivered.Value(), ip.PacketsSent.Value(), ip.MalformedPacketsReceived.Value())
}

// leaseOf is the card name's lease and when it was got.
func (s *Stack) leaseOf(name string) (Lease, time.Time, bool) {
	s.mu.Lock()
	c := s.cards[name]
	s.mu.Unlock()
	if c == nil {
		return Lease{}, time.Time{}, false
	}
	return c.lease.get()
}
