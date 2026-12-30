//go:build burrow

package main

// netroot.go - the root's /etc/net.conf (W59-S03, BUG-0314): when the root
// is mounted in the initrd's place, the cards its file names get its
// settings, before any program runs. It wins over the kargs' net=dhcp for
// those cards, since it is the machine's own; a card whose settings do not
// change is left alone. Never stops a boot: a file with a wrong line is a
// warning, and the network stays as it was. Docs:
// docs/04-plan/waves/WAVE-59-loose-ends.md (S03), net.conf(5).

import (
	"io/fs"
	"reflect"
	"slices"

	"burrow/kernel/netstack"
)

// rootMounted takes the root's settings and writes the routing card's DNS
// servers again (W42-S07): a lease that came before the root (a USB stick
// is found after the card that DHCP ran on) met only the initrd's
// read-only /etc.
func (n *netCards) rootMounted() {
	n.readRoot()
	n.mu.Lock()
	n.dnsSet = ""
	n.mu.Unlock()
	n.routing()
}

// readRoot applies the root's net.conf.
func (n *netCards) readRoot() {
	l := n.log.With("net")
	data, err := fs.ReadFile(n.k.fs, netConf)
	if err != nil {
		return // none: the initrd's stays
	}
	cs, err := netstack.RootConfigs(data, n.confs.initrd)
	if err != nil {
		l.Warnf("the root's /etc/net.conf: %v; not used", err)
		return
	}
	if cs == nil {
		return
	}
	n.mu.Lock()
	n.confs.root = cs
	names := make([]string, 0, len(n.held))
	for name := range n.held {
		names = append(names, name)
	}
	n.mu.Unlock()
	slices.Sort(names)
	l.Infof("the root's /etc/net.conf")
	for _, name := range names {
		n.rejoin(name)
	}
}

// rejoin gives the card name its settings anew if they are not those it
// joined with. A card still joining sees to it itself (join).
func (n *netCards) rejoin(name string) {
	n.mu.Lock()
	dev, used := n.held[name], n.used[name]
	n.mu.Unlock()
	if dev == nil || reflect.DeepEqual(used, n.config(name)) || !n.k.net.RemoveCard(name, dev) {
		return
	}
	n.release(name, dev)
	n.join(name, dev, true)
}

// ownDNS says whether the root's file names servers for the card name:
// /etc/resolv.conf then gets them without a lease too.
func (n *netCards) ownDNS(name string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.confs.root[name].DNS) > 0
}
