//go:build burrow

package main

// The network at boot (W17): pages for card DMA, a lease from a DHCP server
// when net.conf or the kargs (net=dhcp) ask for one (W23-S05), a first
// check that eth0's link carries frames (an ARP for the gateway, before
// the card joins the stack), then the card in the TCP/IP stack with the
// addresses and a ping of the gateway; since W42-S02 every card, joined
// and left while the kernel runs (netcards.go). Never waits long: no
// network (or no lease) is not an error.

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"net/netip"
	"os"
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/klog"
	"burrow/kernel/netdev"
	"burrow/kernel/netstack"
	"burrow/kernel/nfnl"
	"burrow/kernel/random"
	"burrow/kernel/usb"
)

// QEMU's user network (slirp), when /etc/net.conf is missing: Burrow is
// 10.0.2.15, the gateway 10.0.2.2.
var defaultNet = netstack.Config{
	Addr:    netip.MustParsePrefix("10.0.2.15/24"),
	Gateway: netip.MustParseAddr("10.0.2.2"),
	DNS:     []netip.Addr{netip.MustParseAddr("10.0.2.3")},
}

const (
	arpTries = 3
	arpWait  = 500 * time.Millisecond
	pingWait = 2 * time.Second
	linkPoll = 500 * time.Millisecond // how often the cards' links are read (W42-S02)
	netConf  = "etc/net.conf"
)

// dmaPage is driver.Env.DMAPage: a frame from the nucleus (zeroed,
// physical, never moved), seen through the physmap.
func dmaPage() (uint64, []byte, error) {
	pa, err := amd64.Nucleus{}.PageAlloc()
	if err != nil {
		return 0, nil, err
	}
	return pa, amd64.PhysBytes(pa, 4096), nil
}

// dmaPage32 is driver.Env.DMAPage32: dmaPage below 4 GiB (BUG-0243).
func dmaPage32() (uint64, []byte, error) {
	pa, err := amd64.Nucleus{}.PageAllocBelow(1 << 32)
	if err != nil {
		return 0, nil, err
	}
	return pa, amd64.PhysBytes(pa, 4096), nil
}

// startNetwork starts the stack with loopback, then joins every card
// registered (eth0 first, its link checked by an ARP for the gateway
// before and a ping after, W17-S01) and watches for cards that come and
// go while it runs (W42-S02, netcards.go).
func (k *kernel) startNetwork(log *klog.Logger) {
	l := log.With("net")
	nfnl.SetLog(log.With("nft").Warnf) // W41-S06: gVisor's nftables warnings
	s, err := netstack.New(nil, netstack.Config{})
	if err != nil {
		l.Errorf("%v", err)
		return
	}
	k.net = s
	k.cards = newNetCards(k, log, k.netConfigs(l))
	s.Listen(k.cards.changed)
	netdev.Watch(k.cards.event) // before the list: a card registered meanwhile is in both, and joined once
	names := netdev.Names()
	if len(names) == 0 {
		l.Infof("no card: loopback only")
	}
	for _, name := range names {
		if nic, ok := netdev.Get(name); ok {
			k.cards.join(name, nic, true)
		}
	}
	s.WatchLinks(linkPoll)
}

// pingGateway is the boot's last check on eth0: the stack reaches the
// gateway and back.
func pingGateway(l *klog.Logger, s *netstack.Stack, gw netip.Addr) {
	rtt, err := s.Ping(gw, pingWait)
	if err != nil {
		l.Warnf("%v", err)
		return
	}
	l.Infof("%v answers ping in %d ms", gw, rtt.Milliseconds())
}

// netConfigs reads the cards of the initrd's /etc/net.conf (the root's
// comes later, netroot.go), or uses QEMU's addresses for
// eth0; the kargs word net=dhcp asks for DHCP on every card whatever the
// file says.
func (k *kernel) netConfigs(l *klog.Logger) netConfs {
	c := netConfs{cards: map[string]netstack.Config{"eth0": defaultNet}}
	if data, err := fs.ReadFile(k.fs, netConf); err == nil {
		c.initrd = data
		cs, err := netstack.ParseConfigs(bytes.NewReader(data))
		if err != nil {
			l.Warnf("%v; using %v", err, defaultNet.Addr)
		} else {
			if _, ok := cs["eth0"]; !ok {
				cs["eth0"] = defaultNet
			}
			c.cards = cs
		}
	}
	for _, a := range os.Args[1:] {
		if a == "net=dhcp" {
			c.dhcpAll = true
		}
	}
	return c
}

// usbNetKargs applies kargs usbnet=rndis before USB devices are
// enumerated: a device offering RNDIS and a standard configuration is set
// to RNDIS (W42-S01; a test's way to reach both on QEMU's usb-net).
func usbNetKargs() {
	for _, a := range os.Args[1:] {
		if a == "usbnet=rndis" {
			usb.SetPreferRNDIS(true)
		}
	}
}

// dhcp asks for a lease on raw frames (the card is not in the stack
// yet); with none, eth0 uses the fixed addresses (or QEMU's) and another
// card has no address.
func dhcp(l *klog.Logger, name string, nic netdev.Device, cfg netstack.Config) (netstack.Config, *netstack.Lease) {
	link := netstack.FrameLink(nic)
	lease, err := netstack.Acquire(link, nic.MAC(), randomXID())
	link.Close()
	if err != nil {
		if !cfg.Addr.IsValid() && name == "eth0" {
			cfg.Addr, cfg.Gateway, cfg.DNS = defaultNet.Addr, defaultNet.Gateway, defaultNet.DNS
		}
		if cfg.Addr.IsValid() {
			l.Warnf("%s dhcp: %v; using %v", name, err, cfg.Addr)
		} else {
			l.Warnf("%s dhcp: %v; no address", name, err)
		}
		return cfg, nil
	}
	cfg.Addr, cfg.Gateway, cfg.DNS = lease.Addr, lease.Gateway, lease.DNS
	l.Infof("%s dhcp %v via %v, lease %v from %v", name, lease.Addr, lease.Gateway, lease.Time, lease.Server)
	return cfg, &lease
}

// writeResolv puts the routing card's DNS servers (its lease's, or the
// root's net.conf's) in
// /etc/resolv.conf when /etc can be written (an ext2 root); the initrd's
// stays otherwise. It reports whether the file was written.
func (k *kernel) writeResolv(l *klog.Logger, name string, dns []netip.Addr, leased bool) bool {
	if len(dns) == 0 {
		return false
	}
	if err := k.fs.WriteFile("etc/resolv.conf", []byte(dnsLines(name, dns, leased))); err != nil {
		l.Infof("resolv.conf kept (%v)", err)
		return false
	}
	l.Infof("resolv.conf from %s: %v", name, dns)
	return true
}

// randomXID is a DHCP transaction id.
func randomXID() uint32 {
	var b [4]byte
	random.Kernel.Read(b[:])
	return binary.LittleEndian.Uint32(b[:])
}

// driverOf names the card's driver for the log (e1000 unless it says).
func driverOf(nic netdev.Device) string {
	if d, ok := nic.(interface{ Driver() string }); ok {
		return d.Driver()
	}
	return "e1000"
}

// checkLink asks eth0's network who the gateway is: the answer proves
// frames go out and come back through the driver.
func checkLink(l *klog.Logger, nic netdev.Device, cfg netstack.Config) {
	mac, err := netdev.Resolve(nic, cfg.Addr.Addr(), cfg.Gateway, arpTries, arpWait)
	if err != nil {
		l.Warnf("ARP: %v", err)
		return
	}
	l.Infof("%v is at %v", cfg.Gateway, mac)
}
