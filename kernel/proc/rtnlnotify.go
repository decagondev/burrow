package proc

// rtnlnotify.go - rtnetlink's notifications (W42-S02): a NETLINK_ROUTE
// socket that binds with nl_groups, or joins a group with
// NETLINK_ADD_MEMBERSHIP, hears the kernel's cards change the first
// network namespace: RTM_NEWLINK when a card joins or its link goes up or
// down, RTM_DELLINK when it leaves, RTM_NEWADDR and RTM_DELADDR for its
// address, RTM_NEWROUTE and RTM_DELROUTE (with RTA_PRIORITY, the metric)
// as its routes come and go, each as its own datagram with sequence 0
// and port 0, as Linux's. A link a program brings up or down or gives an
// MTU or address, over rtnetlink or by ioctl, is told in its own namespace
// (W56-S05: wireguard-go starts its tunnel when it hears its device come
// up); links, addresses and routes a program adds are not told yet. Never blocks the stack: a message is queued and the reader
// woken. Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S02).

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"syscall"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const (
	netlinkAddMembership  = 1
	netlinkDropMembership = 2
	rtaPriority           = 6

	rtmgrpLink      = 1 << (1 - 1) // RTNLGRP_LINK
	rtmgrpIPv4Addr  = 1 << (5 - 1) // RTNLGRP_IPV4_IFADDR
	rtmgrpIPv4Route = 1 << (7 - 1) // RTNLGRP_IPV4_ROUTE
	rtmgrpIPv6Addr  = 1 << (9 - 1) // RTNLGRP_IPV6_IFADDR
)

// SetCards gives the system the kernel's stack of cards: its changes go
// to the first namespace's listening sockets, and links and routes are
// reported with its carrier and metrics.
func (s *System) SetCards(st *netstack.Stack) {
	s.cards = st
	st.Listen(s.cardChanged)
}

// listen makes groups the socket's (0: none) and keeps it, or not, with
// its namespace's listeners.
func (s *netlinkSock) listen(groups uint32) {
	if s.proto != netlinkRoute {
		return
	}
	s.groups.Store(groups)
	ns := s.ns
	ns.mu.Lock()
	if groups == 0 {
		delete(ns.subs, s)
	} else {
		if ns.subs == nil {
			ns.subs = map[*netlinkSock]bool{}
		}
		ns.subs[s] = true
	}
	ns.mu.Unlock()
}

// tell queues msg for every socket of ns in group.
func (ns *netNS) tell(group uint32, msg []byte) {
	ns.mu.Lock()
	var to []*netlinkSock
	for s := range ns.subs {
		if s.groups.Load()&group != 0 {
			to = append(to, s)
		}
	}
	ns.mu.Unlock()
	for _, s := range to {
		s.mu.Lock()
		s.queue = append(s.queue, msg)
		close(s.more)
		s.more = make(chan struct{})
		s.mu.Unlock()
	}
}

// cardChanged turns one of the stack's changes into its message.
func (s *System) cardChanged(c netstack.Change) {
	ns := s.rootNet()
	n := nicView{index: int32(c.NIC), name: c.Name}
	switch c.Kind {
	case netstack.LinkNew:
		if msg := s.linkNow(ns, c.NIC); msg != nil {
			ns.tell(rtmgrpLink, msg)
		}
	case netstack.LinkGone:
		ns.tell(rtmgrpLink, retype(linkMsg(n, 0, 0, 0), rtmDellink))
	case netstack.AddrNew, netstack.AddrGone:
		typ, group := uint16(rtmNewaddr), uint32(rtmgrpIPv4Addr)
		if c.Kind == netstack.AddrGone {
			typ = rtmDeladdr
		}
		a := addrView{family: afInet, prefix: c.Addr.Bits(), ip: c.Addr.Addr().AsSlice()}
		if c.Addr.Addr().Is6() {
			a.family, group = afInet6, rtmgrpIPv6Addr
		}
		ns.tell(group, addrMsg(typ, n, a, 0, 0, 0))
	case netstack.RouteNew, netstack.RouteGone:
		typ := uint16(rtmNewroute)
		if c.Kind == netstack.RouteGone {
			typ = rtmDelroute
		}
		id := c.Route.Destination.ID()
		r := routeView{family: afInet, bits: c.Route.Destination.Prefix(), dst: id.AsSlice(), oif: n.index, metric: c.Metric}
		if gw, ok := netip.AddrFromSlice(c.Route.Gateway.AsSlice()); ok && gw.IsValid() {
			r.gw = gw.AsSlice()
		}
		ns.tell(rtmgrpIPv4Route, routeMsg(typ, r, 0, 0, 0))
	}
}

// linkNow is the RTM_NEWLINK that describes nic of ns, nil for none.
func (s *System) linkNow(ns *netNS, nic tcpip.NICID) []byte {
	probe := &netlinkSock{sys: s, ns: ns}
	for _, v := range probe.nics() {
		if v.index == int32(nic) {
			return linkMsg(v, 0, 0, 0)
		}
	}
	return nil
}

// changeLink runs change on nic of ns and tells the namespace's listeners
// if the link is another one after it.
func (s *System) changeLink(ns *netNS, nic tcpip.NICID, change func() syscall.Errno) syscall.Errno {
	before := s.linkNow(ns, nic)
	e := change()
	if after := s.linkNow(ns, nic); after != nil && !bytes.Equal(before, after) {
		ns.tell(rtmgrpLink, after)
	}
	return e
}

// retype sets a message's type.
func retype(msg []byte, typ uint16) []byte {
	binary.LittleEndian.PutUint16(msg[4:], typ)
	return msg
}
