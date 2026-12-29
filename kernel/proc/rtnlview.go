package proc

// rtnlview.go - what rtnetlink reports beyond W29's dumps (W41-S07, for
// netavark): a link's kind (IFLA_LINKINFO's IFLA_INFO_KIND "veth" or
// "bridge"), a veth's peer (IFLA_LINK), a port's bridge (IFLA_MASTER) and
// IFLA_OPERSTATE; RTM_GETLINK for one link by index or name (ENODEV when
// there is none); a link dump filtered by IFLA_MASTER and an address dump
// by ifa_index, as Linux's; and RTM_GETROUTE dumps of the main table (for one address: routeget.go).
// Reads only; changes are netlinkset.go's and rtnlveth.go's. Docs:
// docs/04-plan/waves/WAVE-41-oci-podman.md (S07).

import (
	"encoding/binary"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const (
	rtmGetroute    = 26
	nlmFExcl       = 0x200
	iflaLink       = 5
	iflaOperstate  = 16
	ifOperUp       = 6
	ifOperDown     = 2
	rtaTable       = 15
	rtTableMain    = 254
	rtProtoKernel  = 2
	rtProtoStatic  = 4
	rtnUnicast     = 1
	rtmsgHdrBytes  = 12
	ifaddrIndexOff = 4
)

// nlView is what a request is answered from: the namespace's links and routes.
type nlView struct {
	nics   []nicView
	routes []routeView
}

// routeView is one route of the main table.
type routeView struct {
	family int
	bits   int
	dst    []byte
	gw     []byte // nil: on link
	oif    int32
	metric int // W42-S02: a card's route's (RTA_PRIORITY); 0: none
}

// describe fills in n's kind, peer and master from ns's veths and bridges.
func (ns *netNS) describe(n *nicView) {
	ns.mu.Lock()
	end, br := ns.veths[n.name], ns.bridges[n.name]
	ns.mu.Unlock()
	switch {
	case br != nil:
		n.kind = "bridge"
	case end != nil:
		n.kind = "veth"
		if _, nic := end.Peer().Stack(); nic != 0 {
			n.link = int32(nic)
		}
		if b := end.Master(); b != nil {
			_, nic := b.NIC()
			n.master = int32(nic)
		}
	}
}

// routes is the socket's namespace's route table.
func (s *netlinkSock) routes() []routeView {
	st := s.ns.stack()
	if st == nil {
		return nil
	}
	var out []routeView
	for _, r := range st.GetRouteTable() {
		id := r.Destination.ID()
		v := routeView{family: afInet, bits: r.Destination.Prefix(), dst: id.AsSlice(), oif: int32(r.NIC)}
		if id.Len() == 16 {
			v.family = afInet6
		}
		if r.Gateway.Len() > 0 && r.Gateway != (tcpip.Address{}) {
			v.gw = r.Gateway.AsSlice()
		}
		if s.ns == s.sys.rootNet() && s.sys.cards != nil {
			v.metric = s.sys.cards.RouteMetric(r)
		}
		out = append(out, v)
	}
	return out
}

// linkExtra appends the W41-S07 attributes of n to a link message's body.
func linkExtra(body []byte, n nicView) []byte {
	le := binary.LittleEndian
	oper := byte(ifOperDown)
	if n.up && n.carrier {
		oper = ifOperUp
	}
	body = rtAttr(body, iflaOperstate, []byte{oper})
	if n.kind != "" {
		body = rtAttr(body, iflaLinkinfo, rtAttr(nil, iflaInfoKind, cString(n.kind)))
	}
	if n.link > 0 {
		body = rtAttr(body, iflaLink, le.AppendUint32(nil, uint32(n.link)))
	}
	if n.master > 0 {
		body = rtAttr(body, iflaMaster, le.AppendUint32(nil, uint32(n.master)))
	}
	return body
}

// masterOf is a link dump request's IFLA_MASTER filter, 0 for none.
func masterOf(body []byte) int32 {
	if len(body) < ifinfoBytes {
		return 0
	}
	if m := attrs(body[ifinfoBytes:])[iflaMaster]; len(m) >= 4 {
		return int32(binary.LittleEndian.Uint32(m))
	}
	return 0
}

// indexOf is an address dump request's ifa_index, 0 for none.
func indexOf(body []byte) int32 {
	if len(body) < ifaddrBytes {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(body[ifaddrIndexOff:]))
}

// linkGet answers RTM_GETLINK for the link the request's index or
// IFLA_IFNAME names.
func linkGet(nics []nicView, body []byte, seq, pid uint32) ([]byte, syscall.Errno) {
	if len(body) < ifinfoBytes {
		return nil, syscall.EINVAL
	}
	index := int32(binary.LittleEndian.Uint32(body[4:]))
	name := cstr(attrs(body[ifinfoBytes:])[iflaIfname])
	for _, n := range nics {
		if (index > 0 && n.index == index) || (index <= 0 && name != "" && n.name == name) {
			return linkMsg(n, 0, seq, pid), 0
		}
	}
	return nil, syscall.ENODEV
}

// routeDump is the answer to RTM_GETROUTE with NLM_F_DUMP for family
// (AF_UNSPEC: every route): the main table, as Linux's RTM_NEWROUTEs.
func routeDump(routes []routeView, family int, seq, pid uint32) []byte {
	var out []byte
	for _, r := range routes {
		if family != 0 && family != r.family {
			continue
		}
		out = append(out, routeMsg(rtmNewroute, r, nlmFMulti, seq, pid)...)
	}
	return append(out, nlMsg(nlmsgDone, nlmFMulti, seq, pid, make([]byte, 4))...)
}

// routeMsg is RTM_NEWROUTE or RTM_DELROUTE (typ) for r.
func routeMsg(typ uint16, r routeView, flags uint16, seq, pid uint32) []byte {
	le := binary.LittleEndian
	proto, scope := byte(rtProtoKernel), byte(rtScopeLink)
	if r.gw != nil {
		proto, scope = rtProtoStatic, rtScopeUniverse
	}
	body := []byte{byte(r.family), byte(r.bits), 0, 0, rtTableMain, proto, scope, rtnUnicast, 0, 0, 0, 0}
	body = rtAttr(body, rtaTable, le.AppendUint32(nil, rtTableMain))
	if r.bits > 0 {
		body = rtAttr(body, rtaDst, r.dst)
	}
	if r.gw != nil {
		body = rtAttr(body, rtaGateway, r.gw)
	}
	if r.oif > 0 {
		body = rtAttr(body, rtaOif, le.AppendUint32(nil, uint32(r.oif)))
	}
	if r.metric > 0 {
		body = rtAttr(body, rtaPriority, le.AppendUint32(nil, uint32(r.metric)))
	}
	return nlMsg(typ, flags, seq, pid, body)
}
