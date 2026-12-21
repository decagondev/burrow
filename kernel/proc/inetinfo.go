package proc

// inetinfo.go - more inet options .NET's sockets use (W48-S05,
// dotnet/runtime's System.Net.Sockets tests): IP_PKTINFO and
// IPV6_RECVPKTINFO with their control messages (Socket.ReceiveMessageFrom
// reads each datagram's destination and interface), IP_TTL read back and
// set on either family as Linux allows, TCP_FASTOPEN and
// TCP_FASTOPEN_CONNECT kept and read back (gVisor has no fast open: a
// connect sends its data after the handshake, as Linux does when the
// peer has no cookie), SIOCATMARK (0: gVisor keeps no urgent data), and
// connect(AF_UNSPEC) on TCP as Linux's abortive disconnect, and a TCP
// connect to a broadcast or multicast address refused. Since W52-S06
// IP_RECVERR and IPV6_RECVERR (BUG-0247: pasta sets them on every UDP
// socket it relays through and quits on ENOPROTOOPT) switch on gVisor's
// error queue, which MSG_ERRQUEUE reads (inetrecverr.go, BUG-0250).
// Never changes an option it does not name. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

const (
	ipPktinfo          = 8
	ipv6RecvPktinfo    = 49
	ipv6Pktinfo        = 50
	tcpFastopen        = 23
	tcpFastopenConnect = 30
	ipRecvErr          = 11
	ipv6RecvErr        = 25
	msgErrQueue        = 0x2000
	siocatmark         = 0x8905
	defaultTTL         = 64 // Linux's ip_default_ttl
)

// infoOption reads one of them; ok is false for any other option.
func (s *inetSock) infoOption(level, name uint64) (v int, ok bool) {
	so := s.ep.SocketOptions()
	switch {
	case level == solIP && name == ipPktinfo:
		return boolInt(so.GetReceivePacketInfo()), true
	case level == solIPv6 && name == ipv6RecvPktinfo && s.family == afInet6:
		return boolInt(so.GetIPv6ReceivePacketInfo()), true
	case level == solIP && name == ipTTL:
		v, _ = s.ep.GetSockOptInt(tcpip.IPv4TTLOption)
		if v == 0 {
			v = defaultTTL
		}
		return v, true
	case level == solTCP && (name == tcpFastopen || name == tcpFastopenConnect) && s.typ == sockStream:
		defer s.lock()()
		return int(s.fastOpen[boolInt(name == tcpFastopenConnect)]), true
	case isRecvErr(s, level, name):
		if level == solIPv6 {
			return boolInt(s.ep.SocketOptions().GetIPv6RecvError()), true
		}
		return boolInt(s.ep.SocketOptions().GetIPv4RecvError()), true
	}
	return 0, false
}

// setInfoOption sets one of them; ok is false for any other option.
func (s *inetSock) setInfoOption(level, name uint64, v uint32) (e int64, ok bool) {
	so := s.ep.SocketOptions()
	switch {
	case level == solIP && name == ipPktinfo:
		so.SetReceivePacketInfo(v != 0)
	case level == solIPv6 && name == ipv6RecvPktinfo && s.family == afInet6:
		so.SetIPv6ReceivePacketInfo(v != 0)
	case isRecvErr(s, level, name) && level == solIPv6: // BUG-0247, BUG-0250
		so.SetIPv6RecvError(v != 0)
	case isRecvErr(s, level, name):
		so.SetIPv4RecvError(v != 0)
	case level == solIP && name == ipTTL:
		ttl := int32(v)
		if ttl < -1 || ttl == 0 || ttl > 255 {
			return -int64(syscall.EINVAL), true
		}
		if ttl == -1 {
			ttl = 0 // the default
		}
		if err := s.ep.SetSockOptInt(tcpip.IPv4TTLOption, int(ttl)); err != nil {
			return inetErrno(err), true
		}
	case level == solTCP && name == tcpFastopenConnect && s.typ == sockStream:
		if v > 1 {
			return -int64(syscall.EINVAL), true
		}
		defer s.lock()()
		s.fastOpen[1] = int32(v)
	case level == solTCP && name == tcpFastopen && s.typ == sockStream:
		defer s.lock()()
		s.fastOpen[0] = int32(v)
	default:
		return 0, false
	}
	return 0, true
}

// localIPv4 says whether a is one of this stack's IPv4 addresses
// (IP_MULTICAST_IF names an interface by one).
func (s *inetSock) localIPv4(a tcpip.Address) bool {
	return s.st != nil && s.st.CheckLocalAddress(0, ipv4.ProtocolNumber, a) != 0
}

// pktinfoControl is a datagram's IP_PKTINFO and IPV6_PKTINFO, in Linux's
// order (udpv6_recvmsg: an IPv4 datagram on an AF_INET6 socket gets
// IPV6_PKTINFO with the address mapped when IPV6_RECVPKTINFO is set, then
// IP_PKTINFO; .NET's buffer has room for the first alone).
func pktinfoControl(cm tcpip.ReceivableControlMessages, v6info bool, out []byte, room *uint64) ([]byte, bool) {
	ctrunc := false
	put := func(level, typ uint32, data []byte) {
		var c bool
		out, c = putCmsg(out, room, level, typ, data)
		ctrunc = ctrunc || c
	}
	if cm.HasIPPacketInfo {
		if v6info {
			var m [20]byte // struct in6_pktinfo, ::ffff:a.b.c.d
			m[10], m[11] = 0xff, 0xff
			copy(m[12:16], cm.PacketInfo.DestinationAddr.AsSlice())
			binary.LittleEndian.PutUint32(m[16:], uint32(cm.PacketInfo.NIC))
			put(solIPv6, ipv6Pktinfo, m[:])
		}
		var b [12]byte // struct in_pktinfo
		binary.LittleEndian.PutUint32(b[0:], uint32(cm.PacketInfo.NIC))
		copy(b[4:8], cm.PacketInfo.LocalAddr.AsSlice())
		copy(b[8:12], cm.PacketInfo.DestinationAddr.AsSlice())
		put(solIP, ipPktinfo, b[:])
	}
	if cm.HasIPv6PacketInfo {
		var b [20]byte
		copy(b[0:16], cm.IPv6PacketInfo.Addr.AsSlice())
		binary.LittleEndian.PutUint32(b[16:], uint32(cm.IPv6PacketInfo.NIC))
		put(solIPv6, ipv6Pktinfo, b[:])
	}
	return out, ctrunc
}

// disconnect is connect(AF_UNSPEC) on a TCP socket, as Linux's
// tcp_disconnect: a connected one is reset, its blocked calls end with
// ECONNABORTED and the peer reads ECONNRESET (.NET aborts a socket's
// calls this way when it is disposed); a listening one stops listening
// and a blocked accept ends with EINVAL (BUG-0210: .NET's dispose of a
// listener waited for ever); any other is left as it is.
func (s *inetSock) disconnect() int64 {
	switch tcp.EndpointState(s.ep.State()) {
	case tcp.StateEstablished, tcp.StateFinWait1, tcp.StateFinWait2, tcp.StateTimeWait,
		tcp.StateCloseWait, tcp.StateLastAck, tcp.StateClosing:
		s.ep.Abort()
	case tcp.StateListen:
		s.ep.Shutdown(tcpip.ShutdownRead | tcpip.ShutdownWrite) // gVisor wakes the accept, as shutdown(2) on a listener
	}
	return 0
}

// unroutableTCP says whether a TCP connect to a must fail with
// ENETUNREACH, as Linux's tcp_v4_connect and tcp_v6_connect refuse a
// multicast or broadcast destination (the limited broadcast, or a
// subnet's broadcast address on one of this stack's cards).
func (s *inetSock) unroutableTCP(a tcpip.Address) bool {
	switch {
	case a.Len() == 16:
		return a.AsSlice()[0] == 0xff
	case a.Len() != 4:
		return false
	}
	b := a.As4()
	if b == [4]byte{255, 255, 255, 255} || b[0]&0xf0 == 0xe0 {
		return true
	}
	if s.st == nil {
		return false
	}
	for _, addrs := range s.st.AllAddresses() {
		for _, pa := range addrs {
			sub := pa.AddressWithPrefix.Subnet()
			if pa.Protocol == ipv4.ProtocolNumber && sub.Prefix() < 31 && sub.Broadcast() == a {
				return true
			}
		}
	}
	return false
}

const (
	ipOptions    = 4  // IP_OPTIONS
	ipOptionsMax = 40 // the most an IPv4 header holds
)

// setIPOptions keeps IP_OPTIONS' bytes, padded to a multiple of four with
// end-of-list bytes as Linux's ip_options_get does, so getsockopt reads
// them back (W48-S05: .NET's Socket sets one); gVisor sends none.
func (s *inetSock) setIPOptions(b []byte) int64 {
	if s.family != afInet {
		return -int64(syscall.ENOPROTOOPT)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ipOptions = append(b, make([]byte, (4-len(b)%4)%4)...)
	return 0
}

// isRecvErr: IP_RECVERR (either family, as Linux's), or IPV6_RECVERR on
// an IPv6 socket.
func isRecvErr(s *inetSock, level, name uint64) bool {
	return level == solIP && name == ipRecvErr || level == solIPv6 && name == ipv6RecvErr && s.family == afInet6
}
