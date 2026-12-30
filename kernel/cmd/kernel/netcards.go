//go:build burrow

package main

// netcards.go - cards that join and leave the network while the kernel
// runs (W42-S02): every card netdev knows at boot, and every one it hears
// of later (a phone plugged in), gets net.conf's settings for its name
// (eth0's fixed addresses by default, DHCP for any other) and joins the
// stack; a card its driver forgets leaves it. When the default route moves
// to another card the log says so, and /etc/resolv.conf gets that card's
// DNS servers if a lease gave them. Never blocks netdev's callers: each
// card is joined on a goroutine of its own. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S02).

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"burrow/kernel/klog"
	"burrow/kernel/netdev"
	"burrow/kernel/netstack"
)

// netConfs is the initrd's net.conf, its cards, whether the kargs said
// net=dhcp, and the cards of the root's file (netroot.go).
type netConfs struct {
	initrd  []byte
	cards   map[string]netstack.Config
	dhcpAll bool
	root    map[string]netstack.Config // guarded by netCards.mu
}

type netCards struct {
	k      *kernel
	log    *klog.Logger
	confs  netConfs
	mu     sync.Mutex
	held   map[string]netdev.Device   // joined or joining, by name
	used   map[string]netstack.Config // the settings each joined with
	route  string                     // the card the default route went through last
	dnsSet string                     // what resolv.conf was last given
}

func newNetCards(k *kernel, log *klog.Logger, confs netConfs) *netCards {
	return &netCards{k: k, log: log, confs: confs, held: map[string]netdev.Device{}, used: map[string]netstack.Config{}}
}

// config is the settings for the card name.
func (n *netCards) config(name string) netstack.Config {
	n.mu.Lock()
	cfg, ok := n.confs.root[name]
	n.mu.Unlock()
	if ok {
		return cfg
	}
	cfg, ok = n.confs.cards[name]
	if !ok {
		cfg = netstack.Config{DHCP: true} // a card net.conf does not name asks a server
	}
	if n.confs.dhcpAll {
		cfg.DHCP = true
	}
	return cfg
}

// event is netdev's: a card registered or gone.
func (n *netCards) event(e netdev.Event) {
	if !e.Gone {
		go n.join(e.Name, e.Dev, false)
		return
	}
	go func() {
		if n.k.net.RemoveCard(e.Name, e.Dev) {
			n.log.With("net").Infof("%s left", e.Name)
		}
		n.release(e.Name, e.Dev)
	}()
}

func (n *netCards) release(name string, dev netdev.Device) {
	n.mu.Lock()
	if n.held[name] == dev {
		delete(n.held, name)
	}
	n.mu.Unlock()
}

// join gives the card its addresses and joins it to the stack; at boot
// eth0's link is checked before and after (W17-S01).
func (n *netCards) join(name string, dev netdev.Device, boot bool) {
	n.mu.Lock()
	if _, busy := n.held[name]; busy {
		n.mu.Unlock()
		return
	}
	n.held[name] = dev
	n.mu.Unlock()
	l := n.log.With("net")
	cfg := n.config(name)
	n.mu.Lock()
	n.used[name] = cfg
	n.mu.Unlock()
	var lease *netstack.Lease
	if cfg.DHCP {
		cfg, lease = dhcp(l, name, dev, cfg)
	}
	first := boot && name == "eth0"
	if first && cfg.Gateway.IsValid() {
		checkLink(n.log.With(driverOf(dev)), dev, cfg)
	}
	if err := n.k.net.AddCard(name, dev, cfg); err != nil {
		l.Errorf("%v", err)
		n.release(name, dev)
		return
	}
	if now, ok := netdev.Get(name); !ok || now != dev { // gone while it asked for a lease
		n.k.net.RemoveCard(name, dev)
		n.release(name, dev)
		return
	}
	defer n.rejoin(name) // the root's net.conf may have come meanwhile
	if cfg.Addr.IsValid() {
		l.Infof("%s %v, gateway %v", name, cfg.Addr, cfg.Gateway)
	}
	if lease != nil {
		n.k.net.KeepLease(name, *lease, randomXID(), func(x netstack.Lease, err error) {
			if err != nil {
				l.Warnf("%s dhcp renewal: %v", name, err)
				return
			}
			l.Infof("%s dhcp: %v renewed for %v", name, x.Addr, x.Time)
		})
		n.routing() // a lease may have come after the route: its DNS servers
	}
	if first && cfg.Gateway.IsValid() {
		pingGateway(l, n.k.net, cfg.Gateway)
	}
}

// changed hears the stack: a default route that came or went may have
// moved the routing to another card.
func (n *netCards) changed(c netstack.Change) {
	switch c.Kind { // W48-S05: /sys/class/net/<name> while the card is in the stack (sysnet.go)
	case netstack.LinkNew:
		if dev, ok := netdev.Get(c.Name); ok {
			mac := dev.MAC()
			if err := addSysCard(c.Name, int(c.NIC), dev.MTU(), net.HardwareAddr(mac[:]).String()); err != nil {
				n.log.With("net").Warnf("/sys/class/net/%s: %v", c.Name, err)
			}
		}
	case netstack.LinkGone:
		removeSysCard(c.Name)
	}
	if (c.Kind == netstack.RouteNew || c.Kind == netstack.RouteGone) && c.Route.Destination.Prefix() == 0 {
		n.routing()
	}
}

// routing logs a move of the default route and writes the routing card's
// DNS servers into resolv.conf when a lease gave them.
func (n *netCards) routing() {
	name, cfg, leased, ok := n.k.net.Routing()
	own := n.ownDNS(name)
	l := n.log.With("net")
	n.mu.Lock()
	moved := name != n.route
	n.route = name
	dns := fmt.Sprint(cfg.DNS)
	write := ok && (leased || own) && len(cfg.DNS) > 0 && dns != n.dnsSet
	if write {
		n.dnsSet = dns
	}
	n.mu.Unlock()
	switch {
	case moved && ok:
		l.Infof("default route through %s via %v", name, cfg.Gateway)
	case moved:
		l.Infof("no default route")
	}
	if write && !n.k.writeResolv(l, name, cfg.DNS, leased) {
		n.mu.Lock()
		if n.dnsSet == dns {
			n.dnsSet = "" // not written: tried again at the next change, or when the root comes
		}
		n.mu.Unlock()
	}
}

// cardLines are the hardware report's and `net`'s list of cards.
func cardLines(s *netstack.Stack) []string {
	var out []string
	for _, c := range s.Cards() {
		link := "no link"
		if c.LinkUp {
			link = "link"
		}
		addr := "no address"
		if c.Config.Addr.IsValid() {
			addr = c.Config.Addr.String()
		}
		how := "fixed"
		if c.Lease != nil {
			how = "dhcp"
		}
		bus := netdev.BusOf(c.Dev)
		if bus == "" {
			bus = "pci"
		}
		out = append(out, fmt.Sprintf("%s: %s, %s %s, %s, metric %d", c.Name, bus, how, addr, link, c.Metric))
	}
	return out
}

// dnsLines is resolv.conf's text for dns, from name's lease or net.conf.
func dnsLines(name string, dns []netip.Addr, leased bool) string {
	var b strings.Builder
	from := "/etc/net.conf's lines for " + name
	if leased {
		from = name + "'s DHCP lease"
	}
	fmt.Fprintf(&b, "# from %s\n", from)
	for _, a := range slices.Clone(dns) {
		fmt.Fprintf(&b, "nameserver %v\n", a)
	}
	return b.String()
}
