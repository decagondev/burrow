package proc

// inetmcast.go - the multicast options of a UDP socket (W31-S03, Node's
// dgram setMulticastTTL, setMulticastLoopback and setMulticastInterface
// through libuv): IP_MULTICAST_IF (a struct in_addr: 0.0.0.0, or an
// address of this machine), IP_MULTICAST_TTL and IP_MULTICAST_LOOP, and
// IPV6_MULTICAST_IF (an interface index, 0 for any), IPV6_MULTICAST_HOPS
// and IPV6_MULTICAST_LOOP, kept by gVisor and read back by getsockopt.
// Raw sockets keep their own handling (inetopts.go: busybox ping sets
// IP_MULTICAST_TTL and needs nothing from it). Never joins a group: that
// is IP_ADD_MEMBERSHIP, inetgroups.go (W45-S04). Docs: POSIX_COVERAGE.md (54, 55).

import (
	"encoding/binary"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const (
	ipMulticastIf     = 32
	ipMulticastLoop   = 34
	ipv6MulticastIf   = 17
	ipv6MulticastHops = 18
	ipv6MulticastLoop = 19
)

// isMulticastOption says whether (level, name) is one this file serves on s.
func (s *inetSock) isMulticastOption(level, name uint64) bool {
	if s.typ != sockDgram {
		return false
	}
	switch {
	case level == solIP: // an AF_INET6 socket's IPv4 traffic too (W45-S04)
		return name == ipMulticastIf || name == ipMulticastTTL || name == ipMulticastLoop
	case level == solIPv6 && s.family == afInet6:
		return name == ipv6MulticastIf || name == ipv6MulticastHops || name == ipv6MulticastLoop
	}
	return false
}

// setMulticast sets one of them from v, the option's first four bytes.
func (s *inetSock) setMulticast(name uint64, v uint32) int64 {
	var err tcpip.Error
	switch name {
	case ipMulticastIf: // the address as it lies in memory
		var a [4]byte
		binary.LittleEndian.PutUint32(a[:], v)
		o := tcpip.MulticastInterfaceOption{}
		if v != 0 {
			o.InterfaceAddr = tcpip.AddrFrom4(a)
			if !s.localIPv4(o.InterfaceAddr) { // W48-S05: as Linux, an address of this machine
				return -int64(syscall.EADDRNOTAVAIL)
			}
		}
		err = s.ep.SetSockOpt(&o)
	case ipMulticastTTL, ipv6MulticastHops: // -1 is the default, 1
		ttl := int32(v)
		if ttl < -1 || ttl > 255 {
			return -int64(syscall.EINVAL)
		}
		if ttl == -1 {
			ttl = 1
		}
		err = s.ep.SetSockOptInt(tcpip.MulticastTTLOption, int(ttl))
	case ipMulticastLoop, ipv6MulticastLoop:
		s.ep.SocketOptions().SetMulticastLoop(v != 0)
	case ipv6MulticastIf:
		err = s.ep.SetSockOptInt(tcpip.IPv6MulticastInterfaceOption, int(int32(v)))
		if _, unknown := err.(*tcpip.ErrUnknownNICID); unknown {
			return -int64(syscall.ENODEV) // as Linux for an index with no interface
		}
	}
	if err != nil {
		return inetErrno(err)
	}
	return 0
}

// multicast reads one of them back as Linux's int (in_addr for IP_MULTICAST_IF).
func (s *inetSock) multicast(name uint64) []byte {
	var v int
	switch name {
	case ipMulticastIf:
		var o tcpip.MulticastInterfaceOption
		s.ep.GetSockOpt(&o)
		var b [4]byte
		if o.InterfaceAddr.Len() == 4 {
			copy(b[:], o.InterfaceAddr.AsSlice())
		}
		return b[:]
	case ipMulticastTTL, ipv6MulticastHops:
		v, _ = s.ep.GetSockOptInt(tcpip.MulticastTTLOption)
	case ipMulticastLoop, ipv6MulticastLoop:
		v = boolInt(s.ep.SocketOptions().GetMulticastLoop())
	case ipv6MulticastIf:
		v, _ = s.ep.GetSockOptInt(tcpip.IPv6MulticastInterfaceOption)
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return b[:]
}

// setMulticastIfMreqn is IP_MULTICAST_IF given a struct ip_mreqn (W48-S05:
// .NET names an interface by its index this way), as Linux's
// do_ip_setsockopt: an index picks that interface, ENODEV when there is
// none; an index of 0 falls back to the address.
func (s *inetSock) setMulticastIfMreqn(b [12]byte) int64 {
	idx := binary.LittleEndian.Uint32(b[8:])
	if idx == 0 {
		return s.setMulticast(ipMulticastIf, binary.LittleEndian.Uint32(b[4:8]))
	}
	if !s.st.HasNIC(tcpip.NICID(idx)) {
		return -int64(syscall.ENODEV)
	}
	if err := s.ep.SetSockOpt(&tcpip.MulticastInterfaceOption{NIC: tcpip.NICID(idx)}); err != nil {
		return inetErrno(err)
	}
	return 0
}
