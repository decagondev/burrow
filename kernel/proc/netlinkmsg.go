package proc

// netlinkmsg.go - the rtnetlink messages Burrow answers (W29-S04), in
// Linux's layout (<linux/netlink.h>, <linux/rtnetlink.h>): a dump of the
// links (RTM_NEWLINK with IFLA_IFNAME, IFLA_ADDRESS, IFLA_MTU) and of
// their addresses (RTM_NEWADDR with IFA_ADDRESS, IFA_LOCAL, IFA_LABEL),
// each ended by NLMSG_DONE, and NLMSG_ERROR for anything else. Pure:
// interfaces come in as nicView, bytes go out. It never decides what a
// socket does with them (netlink.go). Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	nlmsgHdrBytes = 16
	nlmsgError    = 2
	nlmsgDone     = 3
	nlmFRequest   = 0x1
	nlmFMulti     = 0x2
	nlmFAck       = 0x4
	nlmFDump      = 0x300 // NLM_F_ROOT|NLM_F_MATCH; Linux takes either for a dump (BUG-0338)

	rtmNewlink = 16
	rtmGetlink = 18
	rtmNewaddr = 20
	rtmGetaddr = 22

	iflaAddress = 1
	iflaIfname  = 3
	iflaMtu     = 4
	ifaAddress  = 1
	ifaLocal    = 2
	ifaLabel    = 3

	iffUp        = 0x1
	iffBroadcast = 0x2
	iffLoopback  = 0x8
	iffRunning   = 0x40
	iffMulticast = 0x1000
	iffLowerUp   = 0x10000

	arphrdEther     = 1
	arphrdLoopback  = 772
	rtScopeUniverse = 0
	rtScopeLink     = 253
	rtScopeHost     = 254
)

// nicView is one interface as the messages need it.
type nicView struct {
	index    int32
	name     string
	mac      []byte
	mtu      uint32
	up       bool
	loopback bool
	carrier  bool // W42-S02: a card's link (IFF_RUNNING, IFF_LOWER_UP); up alone for others
	addrs    []addrView
	kind     string // W41-S07: "veth", "bridge", else ""
	link     int32  // a veth's peer's index (in the peer's namespace)
	master   int32  // the bridge a port belongs to
}

// addrView is one of its addresses: family AF_INET or AF_INET6.
type addrView struct {
	family int
	prefix int
	ip     []byte
}

// nlMsg is a netlink message: header, then body padded to 4 bytes.
func nlMsg(typ, flags uint16, seq, pid uint32, body []byte) []byte {
	b := make([]byte, nlmsgHdrBytes, nlmsgHdrBytes+len(body)+3)
	le := binary.LittleEndian
	le.PutUint32(b[0:], uint32(nlmsgHdrBytes+len(body)))
	le.PutUint16(b[4:], typ)
	le.PutUint16(b[6:], flags)
	le.PutUint32(b[8:], seq)
	le.PutUint32(b[12:], pid)
	b = append(b, body...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// rtAttr appends one attribute (struct rtattr, padded to 4 bytes).
func rtAttr(b []byte, typ uint16, data []byte) []byte {
	b = binary.LittleEndian.AppendUint16(b, uint16(4+len(data)))
	b = binary.LittleEndian.AppendUint16(b, typ)
	b = append(b, data...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func cString(s string) []byte { return append([]byte(s), 0) }

func linkFlags(n nicView) uint32 {
	f := uint32(0)
	if n.up {
		f |= iffUp
	}
	if n.up && n.carrier {
		f |= iffRunning | iffLowerUp
	}
	if n.loopback {
		return f | iffLoopback
	}
	return f | iffBroadcast | iffMulticast
}

// linkDump is the answer to RTM_GETLINK with NLM_F_DUMP: the links whose
// master is master (W41-S07; 0: every link).
func linkDump(nics []nicView, master int32, seq, pid uint32) []byte {
	var out []byte
	for _, n := range nics {
		if master == 0 || n.master == master {
			out = append(out, linkMsg(n, nlmFMulti, seq, pid)...)
		}
	}
	return append(out, nlMsg(nlmsgDone, nlmFMulti, seq, pid, make([]byte, 4))...)
}

// linkMsg is RTM_NEWLINK describing n.
func linkMsg(n nicView, flags uint16, seq, pid uint32) []byte {
	{
		body := make([]byte, 16) // struct ifinfomsg
		typ := uint16(arphrdEther)
		if n.loopback {
			typ = arphrdLoopback
		}
		binary.LittleEndian.PutUint16(body[2:], typ)
		binary.LittleEndian.PutUint32(body[4:], uint32(n.index))
		binary.LittleEndian.PutUint32(body[8:], linkFlags(n))
		body = rtAttr(body, iflaIfname, cString(n.name))
		mac := n.mac
		if len(mac) == 0 {
			mac = make([]byte, 6)
		}
		body = rtAttr(body, iflaAddress, mac)
		body = rtAttr(body, iflaMtu, binary.LittleEndian.AppendUint32(nil, n.mtu))
		return nlMsg(rtmNewlink, flags, seq, pid, linkExtra(body, n))
	}
}

func addrScope(a addrView) uint8 {
	switch {
	case a.family == afInet && a.ip[0] == 127, a.family == afInet6 && string(a.ip) == string([]byte{15: 1}):
		return rtScopeHost
	case a.family == afInet6 && a.ip[0] == 0xfe && a.ip[1]&0xc0 == 0x80:
		return rtScopeLink
	}
	return rtScopeUniverse
}

// addrDump is the answer to RTM_GETADDR with NLM_F_DUMP for family
// (AF_UNSPEC: every address).
func addrDump(nics []nicView, family int, index int32, seq, pid uint32) []byte {
	var out []byte
	for _, n := range nics {
		if index > 0 && n.index != index { // W41-S07: ifa_index filters, as Linux's strict dumps
			continue
		}
		for _, a := range n.addrs {
			if family != 0 && family != a.family {
				continue
			}
			out = append(out, addrMsg(rtmNewaddr, n, a, nlmFMulti, seq, pid)...)
		}
	}
	return append(out, nlMsg(nlmsgDone, nlmFMulti, seq, pid, make([]byte, 4))...)
}

// addrMsg is RTM_NEWADDR or RTM_DELADDR (typ) for n's address a.
func addrMsg(typ uint16, n nicView, a addrView, flags uint16, seq, pid uint32) []byte {
	body := []byte{byte(a.family), byte(a.prefix), 0, addrScope(a)} // struct ifaddrmsg
	body = binary.LittleEndian.AppendUint32(body, uint32(n.index))
	body = rtAttr(body, ifaAddress, a.ip)
	body = rtAttr(body, ifaLocal, a.ip)
	if a.family == afInet {
		body = rtAttr(body, ifaLabel, cString(n.name))
	}
	return nlMsg(typ, flags, seq, pid, body)
}

// nlError is NLMSG_ERROR for the request req (its header): errno 0 is an ack.
func nlError(req []byte, errno syscall.Errno, pid uint32) []byte {
	le := binary.LittleEndian
	body := le.AppendUint32(nil, uint32(-int32(errno)))
	body = append(body, req[:nlmsgHdrBytes]...)
	return nlMsg(nlmsgError, 0, le.Uint32(req[8:]), pid, body)
}

// nlAnswer is what the kernel says to one datagram of requests: a dump
// for RTM_GETLINK or RTM_GETADDR, a change through change (W39-S06:
// netlinkset.go; nil refuses them), else EOPNOTSUPP; an ack where asked.
func nlAnswer(req []byte, v nlView, pid uint32, change func(typ, flags uint16, body []byte) syscall.Errno) [][]byte {
	var out [][]byte
	le := binary.LittleEndian
	for len(req) >= nlmsgHdrBytes {
		l := int(le.Uint32(req))
		if l < nlmsgHdrBytes || l > len(req) {
			break
		}
		typ, flags, seq := le.Uint16(req[4:]), le.Uint16(req[6:]), le.Uint32(req[8:])
		family := 0
		if l > nlmsgHdrBytes {
			family = int(req[nlmsgHdrBytes])
		}
		switch {
		case flags&nlmFRequest == 0: // not a request: nothing to answer
		case typ == rtmGetlink && flags&nlmFDump != 0:
			out = append(out, linkDump(v.nics, masterOf(req[nlmsgHdrBytes:l]), seq, pid))
		case typ == rtmGetlink: // W41-S07: one link, by index or name
			m, e := linkGet(v.nics, req[nlmsgHdrBytes:l], seq, pid)
			if e != 0 {
				out = append(out, nlError(req[:l], e, pid))
				flags &^= nlmFAck
			} else {
				out = append(out, m)
			}
		case typ == rtmGetaddr && flags&nlmFDump != 0:
			out = append(out, addrDump(v.nics, family, indexOf(req[nlmsgHdrBytes:l]), seq, pid))
		case typ == rtmGetroute && flags&nlmFDump != 0: // W41-S07
			out = append(out, routeDump(v.routes, family, seq, pid))
		case typ == rtmGetroute: // W56-S05: the route to one address (routeget.go)
			m, e := routeGet(v, req[nlmsgHdrBytes:l], seq, pid)
			if e != 0 {
				out = append(out, nlError(req[:l], e, pid))
				flags &^= nlmFAck
			} else {
				out = append(out, m)
			}
		case change != nil && isChange(typ):
			if e := change(typ, flags, req[nlmsgHdrBytes:l]); e != 0 {
				out = append(out, nlError(req[:l], e, pid))
				flags &^= nlmFAck
			}
		default: // the error is the request's answer, ack or not
			out = append(out, nlError(req[:l], syscall.EOPNOTSUPP, pid))
			flags &^= nlmFAck
		}
		// a dump ends with its NLMSG_DONE and no ack, as Linux's netlink_dump
		// (W41-S09: pasta acks every request, and an ack after a dump's
		// DONE was read as the answer to its next request)
		if flags&nlmFAck != 0 && flags&nlmFRequest != 0 && flags&nlmFDump != nlmFDump {
			out = append(out, nlError(req[:l], 0, pid))
		}
		req = req[min((l+3)&^3, len(req)):]
	}
	return out
}

// isChange says whether typ is one of the requests netlinkset.go applies.
func isChange(typ uint16) bool {
	switch typ {
	case rtmNewlink, rtmDellink, rtmSetlink, rtmNewaddr, rtmDeladdr, rtmNewroute, rtmDelroute:
		return true
	}
	return false
}
