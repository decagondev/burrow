package netstack

// routes.go - which routes the cards get (W42-S02): a card with a link and
// an address has its subnet's route and, with a gateway, a default route
// through it; a card without a link has none, so traffic moves to the
// next card at once. Each route carries its card's metric, lower first:
// net.conf's, else 100 for a wired card and 200 for one on USB (a phone
// or an adapter), so a wired card with a link takes the default route and
// a tethered phone takes it back when the cable is out. gVisor uses the
// first route that matches among those of the longest prefix, so the
// cards' routes are put back in metric order after every change; routes
// others added (rtnetlink, jails' bridges) are left alone. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S02).

import (
	"net/netip"
	"sort"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"

	"burrow/kernel/netdev"
)

const (
	MetricWired = 100
	MetricUSB   = 200
)

// cardRoute is a route the cards put in the table, with its metric.
type cardRoute struct {
	tcpip.Route
	metric int
	card   string
}

func metricOf(dev netdev.Device, cfg Config) int {
	switch {
	case cfg.Metric > 0:
		return cfg.Metric
	case netdev.BusOf(dev) == "usb":
		return MetricUSB
	}
	return MetricWired
}

// wantedLocked is the cards' routes as they should be now, in the order
// they go in: subnets and defaults each by metric, then name.
func (s *Stack) wantedLocked() []cardRoute {
	var cs []*card
	for _, c := range s.cards {
		if c.up && c.cfg.Addr.IsValid() {
			cs = append(cs, c)
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].metric != cs[j].metric {
			return cs[i].metric < cs[j].metric
		}
		return cs[i].name < cs[j].name
	})
	var out []cardRoute
	for _, c := range cs {
		out = append(out, cardRoute{Route: tcpip.Route{Destination: subnetOf(c.cfg.Addr.Masked()), NIC: c.nic}, metric: c.metric, card: c.name})
	}
	for _, c := range cs {
		if c.cfg.Gateway.IsValid() {
			r := tcpip.Route{Destination: header.IPv4EmptySubnet, Gateway: Addr(c.cfg.Gateway), NIC: c.nic}
			out = append(out, cardRoute{Route: r, metric: c.metric, card: c.name})
		}
	}
	return out
}

func sameRoute(a, b tcpip.Route) bool {
	return a.Destination == b.Destination && a.Gateway == b.Gateway && a.NIC == b.NIC
}

func hasSame(rs []cardRoute, r tcpip.Route) bool {
	for _, x := range rs {
		if sameRoute(x.Route, r) {
			return true
		}
	}
	return false
}

func hasRoute(rs []cardRoute, r cardRoute) bool {
	for _, x := range rs {
		if sameRoute(x.Route, r.Route) && x.metric == r.metric {
			return true
		}
	}
	return false
}

// reroute puts the cards' routes in the table as wantedLocked says and
// tells what went and what came.
func (s *Stack) reroute() {
	s.mu.Lock()
	old, want := s.installed, s.wantedLocked()
	// one new table, never a moment without the cards' routes (traffic
	// on a card that stays would find no route); others' routes keep
	// their places ahead of the cards' among routes of one length
	var table []tcpip.Route
	for _, r := range s.GetRouteTable() {
		if !hasSame(old, r) {
			table = append(table, r)
		}
	}
	for _, r := range want {
		table = append(table, r.Route)
	}
	s.SetRouteTable(table)
	s.installed = want
	s.mu.Unlock()
	for _, r := range old {
		if !hasRoute(want, r) {
			s.tell(Change{Kind: RouteGone, Name: r.card, NIC: r.NIC, Route: r.Route, Metric: r.metric})
		}
	}
	for _, r := range want {
		if !hasRoute(old, r) {
			s.tell(Change{Kind: RouteNew, Name: r.card, NIC: r.NIC, Route: r.Route, Metric: r.metric})
		}
	}
}

// RouteMetric is the metric of r if it is one of the cards' routes (0:
// not one; rtnetlink's RTA_PRIORITY).
func (s *Stack) RouteMetric(r tcpip.Route) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.installed {
		if sameRoute(x.Route, r) {
			return x.metric
		}
	}
	return 0
}

// Routing is the card the default route goes through now, with its
// address configuration and whether a DHCP lease gave it (ok false: no
// card has a default route).
func (s *Stack) Routing() (name string, cfg Config, leased, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.installed {
		if r.Destination.Prefix() == 0 {
			c := s.cards[r.card]
			if c == nil {
				break
			}
			_, _, leased = c.lease.get()
			return c.name, c.cfg, leased, true
		}
	}
	return "", Config{}, false, false
}

// Gateway is the default route's gateway (invalid: none).
func (s *Stack) Gateway() netip.Addr {
	_, cfg, _, ok := s.Routing()
	if !ok {
		return netip.Addr{}
	}
	return cfg.Gateway
}
