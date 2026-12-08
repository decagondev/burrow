package proc

// inetgroups.go - multicast group membership and the IPv4 options a
// dual-stack socket takes too (W45-S04, OpenJDK's java/net and
// DatagramChannel tests): IP_ADD_MEMBERSHIP and IP_DROP_MEMBERSHIP (struct
// ip_mreq or ip_mreqn), IPV6_ADD_MEMBERSHIP and IPV6_DROP_MEMBERSHIP
// (struct ipv6_mreq), MCAST_JOIN_GROUP and MCAST_LEAVE_GROUP (struct
// group_req), on an AF_INET6 socket for IPv4 groups as well, as Linux takes
// them. A join is the interface's (gVisor's JoinGroup, counted), kept by
// the socket and left at its drop or close; the interface is the one
// named, else the route to the group's, else the first interface up
// (multicastNIC), as a datagram sent to a group with no route goes out
// (groupRoute). A drop naming no interface drops the socket's join of the
// group wherever it is, as Linux's (joinedNIC). Source-specific joins and
// blocking are ENOPROTOOPT (Java calls that unsupported). IP_MULTICAST_ALL,
// IP_TOS and SO_OOBINLINE are kept per socket; IP_MULTICAST_ALL 0 is applied
// by inetfilter.go.
// Docs: POSIX_COVERAGE.md (54, 55).

import (
	"encoding/binary"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

const (
	ipTOS              = 1
	ipAddMembership    = 35
	ipDropMembership   = 36
	ipUnblockSource    = 37
	ipBlockSource      = 38
	ipAddSourceMember  = 39
	ipDropSourceMember = 40
	ipMulticastAll     = 49
	ipv6MulticastAll   = 29
	ipv6AddMembership  = 20
	ipv6DropMembership = 21
	mcastJoinGroup     = 42
	mcastLeaveGroup    = 45
	soOOBInline        = 10
)

// group is one membership: the interface and the group's address.
type group struct {
	nic  tcpip.NICID
	addr tcpip.Address
}

// isGroupOption says whether (level, name) is a membership change.
func isGroupOption(level, name uint64) bool {
	switch {
	case (level == solIP || level == solIPv6) && name >= mcastJoinGroup && name <= 48: // MCAST_*, at either level
		return true
	case level == solIP:
		return name >= ipAddMembership && name <= ipDropSourceMember
	case level == solIPv6:
		return name == ipv6AddMembership || name == ipv6DropMembership
	}
	return false
}

// setGroup joins or leaves the group b (the option's bytes) names.
func (s *inetSock) setGroup(level, name uint64, b []byte) int64 {
	if s.typ == sockStream {
		return -int64(syscall.ENOPROTOOPT)
	}
	var g group
	var ifAddr tcpip.Address
	join := name == ipAddMembership || name == ipv6AddMembership || name == mcastJoinGroup
	switch {
	case level == solIP && (name == ipAddMembership || name == ipDropMembership):
		if len(b) < 8 {
			return -int64(syscall.EINVAL)
		}
		g.addr = tcpip.AddrFrom4([4]byte(b[0:4]))
		if len(b) >= 12 { // ip_mreqn: the index first, then the address
			g.nic = tcpip.NICID(binary.LittleEndian.Uint32(b[8:]))
		}
		if a := [4]byte(b[4:8]); a != [4]byte{} && g.nic == 0 {
			ifAddr = tcpip.AddrFrom4(a)
		}
	case level == solIPv6 && (name == ipv6AddMembership || name == ipv6DropMembership):
		if len(b) < 20 {
			return -int64(syscall.EINVAL)
		}
		g.addr = tcpip.AddrFrom16([16]byte(b[0:16]))
		g.nic = tcpip.NICID(binary.LittleEndian.Uint32(b[16:]))
	case name == mcastJoinGroup || name == mcastLeaveGroup: // group_req: index, then a sockaddr_storage at 8
		if len(b) < 8+28 {
			return -int64(syscall.EINVAL)
		}
		g.nic = tcpip.NICID(binary.LittleEndian.Uint32(b[0:]))
		switch binary.LittleEndian.Uint16(b[8:]) {
		case afInet:
			g.addr = tcpip.AddrFrom4([4]byte(b[12:16]))
		case afInet6:
			g.addr = tcpip.AddrFrom16([16]byte(b[16:32]))
		default:
			return -int64(syscall.EINVAL)
		}
	default: // source-specific membership and blocking
		return -int64(syscall.ENOPROTOOPT)
	}
	return s.changeGroup(g, ifAddr, join)
}

// changeGroup joins or leaves g, finding its interface when none is named.
func (s *inetSock) changeGroup(g group, ifAddr tcpip.Address, join bool) int64 {
	proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
	switch {
	case g.addr.Len() == 4 && header.IsV4MulticastAddress(g.addr):
	case g.addr.Len() == 16 && header.IsV6MulticastAddress(g.addr) && s.family == afInet6:
		proto = ipv6.ProtocolNumber
	default:
		return -int64(syscall.EINVAL)
	}
	if g.nic == 0 && ifAddr.Len() > 0 {
		if g.nic = s.st.CheckLocalAddress(0, proto, ifAddr); g.nic == 0 {
			return -int64(syscall.ENODEV)
		}
	}
	if g.nic == 0 && !join { // Linux's leave naming no interface drops the socket's join of the group
		g.nic = s.joinedNIC(g.addr)
	}
	if g.nic == 0 {
		if r, err := s.st.FindRoute(0, tcpip.Address{}, g.addr, proto, false); err == nil {
			g.nic = r.NICID()
			r.Release()
		} else if g.nic = multicastNIC(s.st); g.nic == 0 {
			return -int64(syscall.ENODEV)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if join == s.groups[g] {
		if join {
			return -int64(syscall.EADDRINUSE) // as Linux for a group joined twice
		}
		return -int64(syscall.EADDRNOTAVAIL)
	}
	var err tcpip.Error
	if join {
		err = s.st.JoinGroup(proto, g.nic, g.addr)
	} else {
		err = s.st.LeaveGroup(proto, g.nic, g.addr)
	}
	if err != nil {
		return inetErrno(err)
	}
	if s.groups == nil {
		s.groups = map[group]bool{}
	}
	if join {
		s.groups[g] = true
	} else {
		delete(s.groups, g)
	}
	return 0
}

// joinedNIC is the interface of s's lowest-numbered join of addr, 0 if none.
func (s *inetSock) joinedNIC(addr tcpip.Address) tcpip.NICID {
	s.mu.Lock()
	defer s.mu.Unlock()
	var nic tcpip.NICID
	for g := range s.groups {
		if g.addr == addr && (nic == 0 || g.nic < nic) {
			nic = g.nic
		}
	}
	return nic
}

// multicastNIC is the interface a group with no route is joined on: Linux
// keeps an ff00::/8 route on every interface (and 224.0.0.0/4 follows the
// default route), so a join naming none finds one; gVisor's table has no
// such routes. The lowest-numbered interface that is up and not loopback,
// else loopback; 0 when none is up.
func multicastNIC(st *stack.Stack) tcpip.NICID {
	var best, lo tcpip.NICID
	for id, info := range st.NICInfo() {
		switch {
		case !info.Flags.Up:
		case info.Flags.Loopback:
			lo = id
		case best == 0 || id < best:
			best = id
		}
	}
	if best == 0 {
		return lo
	}
	return best
}

// groupRoute gives a datagram to a group the interface multicastNIC picks
// when nothing else would send it: no interface in to, none chosen by
// IP_MULTICAST_IF or IPV6_MULTICAST_IF, and no route to the group (Linux's
// ff00::/8 on every interface again; ff01::a, ff02::1:1).
func (s *inetSock) groupRoute(to *tcpip.FullAddress) {
	proto := tcpip.NetworkProtocolNumber(ipv6.ProtocolNumber)
	switch {
	case to.NIC != 0:
		return
	case header.IsV6MulticastAddress(to.Addr):
		if nic, _ := s.ep.GetSockOptInt(tcpip.IPv6MulticastInterfaceOption); nic != 0 {
			return
		}
	case header.IsV4MulticastAddress(to.Addr):
		proto = ipv4.ProtocolNumber
		var o tcpip.MulticastInterfaceOption
		if s.ep.GetSockOpt(&o); o.NIC != 0 || o.InterfaceAddr.Len() > 0 {
			return
		}
	default:
		return
	}
	if r, err := s.st.FindRoute(0, tcpip.Address{}, to.Addr, proto, false); err == nil {
		r.Release()
		return
	}
	to.NIC = multicastNIC(s.st)
}

// leaveGroups leaves every group s joined (at its close).
func (s *inetSock) leaveGroups() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for g := range s.groups {
		proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
		if g.addr.Len() == 16 {
			proto = ipv6.ProtocolNumber
		}
		s.st.LeaveGroup(proto, g.nic, g.addr)
	}
	s.groups = nil
}

// keptOption reads an option this file keeps; ok is false for any other.
func (s *inetSock) keptOption(level, name uint64) (v int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case level == solSocket && name == soOOBInline:
		return boolInt(s.oobInline), true
	case (level == solIP && name == ipMulticastAll || level == solIPv6 && name == ipv6MulticastAll && s.family == afInet6) && s.typ != sockStream:
		return boolInt(!s.noMcastAll), true
	case level == solIP && name == ipTOS:
		v, _ := s.ep.GetSockOptInt(tcpip.IPv4TOSOption)
		return v, true
	}
	return 0, false
}

// setKeptOption sets one; ok is false for any other.
func (s *inetSock) setKeptOption(level, name uint64, v uint32) (e int64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case level == solSocket && name == soOOBInline:
		s.oobInline = v != 0
	case (level == solIP && name == ipMulticastAll || level == solIPv6 && name == ipv6MulticastAll && s.family == afInet6) && s.typ != sockStream:
		if s.noMcastAll = v == 0; s.noMcastAll {
			s.filterGroups() // inetfilter.go
		}
	case level == solIP && name == ipTOS: // Linux keeps the low byte
		if err := s.ep.SetSockOptInt(tcpip.IPv4TOSOption, int(v&0xff)); err != nil {
			return inetErrno(err), true
		}
	default:
		return 0, false
	}
	return 0, true
}
