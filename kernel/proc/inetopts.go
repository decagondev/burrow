package proc

// inetopts.go - getsockopt and setsockopt on inet sockets (W17-S03), as
// gVisor's socket options: SO_REUSEADDR, SO_REUSEPORT, SO_KEEPALIVE,
// SO_BROADCAST, SO_SNDBUF, SO_RCVBUF, SO_ERROR, SO_TYPE, SO_DOMAIN,
// SO_PROTOCOL, SO_ACCEPTCONN; TCP_NODELAY and the keepalive timers;
// IP_TTL; IPV6_V6ONLY; since W29-S04 TCP_QUICKACK, IPV6_RECVHOPLIMIT,
// IPV6_RECVTCLASS, IPV6_TCLASS and IPV6_UNICAST_HOPS (the control messages
// in inetcmsg.go). Linger in inetlinger.go; since W48-S05 the timeouts in
// sockwait.go and packet info in inetinfo.go. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"slices"
	"syscall"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

const (
	solIP    = 0
	solTCP   = 6
	solIPv6  = 41
	ipTTL    = 2
	ipv6Only = 26
	// raw ICMP options (W17-S04)
	solICMPv6      = 58
	solRaw         = 255
	icmp6Filter    = 1
	ipv6Checksum   = 7
	ipv6Hoplimit   = 52
	ipMulticastTTL = 33
	tcpNodelay     = 1
	tcpMaxseg      = 2
	tcpKeepidle    = 4
	tcpKeepintvl   = 5
	tcpKeepcnt     = 6

	soReuseaddr = 2
	soBroadcast = 6
	soKeepalive = 9
	soLinger    = 13
	soReuseport = 15
	soRcvtimeo  = 20
	soSndtimeo  = 21
	soProtocol  = 38
	soDomain    = 39

	linuxMinSndbuf = 4608 // SOCK_MIN_SNDBUF
	linuxMinRcvbuf = 2304 // SOCK_MIN_RCVBUF
)

// sockOptioner is what getsockopt and setsockopt need of a socket.
type sockOptioner interface {
	option(level, name uint64) ([]byte, int64)
	setOption(level, name uint64, v uint32) int64
}

// optioner is fd's socket, whichever kind, or -EBADF/-ENOTSOCK.
func (p *Process) optioner(fd uint64) (sockOptioner, int64) {
	if s, _ := p.inetFD(fd); s != nil {
		return s, 0
	}
	if s, _ := p.netlinkFD(fd); s != nil {
		return s, 0
	}
	s, _, e := p.socket(fd)
	if e < 0 {
		return nil, e
	}
	return s, 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *inetSock) option(level, name uint64) ([]byte, int64) {
	if level == solSocket && name == soLinger {
		return s.lingerOption(), 0
	}
	if isTimeoutOption(level, name) { // sockwait.go (W48-S05)
		return timeoutOption(s, name), 0
	}
	if level == solIP && name == ipOptions { // W48-S05 (inetinfo.go)
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Clone(s.ipOptions), 0
	}
	if v, info := s.infoOption(level, name); info { // inetinfo.go (W48-S05)
		return binary.LittleEndian.AppendUint32(nil, uint32(v)), 0
	}
	if level == solTCP && name == tcpInfo && s.typ == sockStream { // W41-S09 (tcpinfo.go)
		return s.tcpInfoOption(), 0
	}
	if s.isMulticastOption(level, name) { // inetmcast.go
		return s.multicast(name), 0
	}
	if v, kept := s.keptOption(level, name); kept { // inetgroups.go (W45-S04)
		return binary.LittleEndian.AppendUint32(nil, uint32(v)), 0
	}
	if v, more := s.moreOption(level, name); more { // inetmore.go (W45-S04)
		return binary.LittleEndian.AppendUint32(nil, uint32(v)), 0
	}
	so := s.ep.SocketOptions()
	var v int
	switch {
	case level == solSocket && name == soType:
		v = s.typ
	case level == solSocket && name == soDomain:
		v = s.family
	case level == solSocket && name == soProtocol:
		v = s.proto
	case level == solSocket && name == soError:
		if err := s.ep.LastError(); err != nil {
			v = int(-inetErrno(err))
		}
	case level == solSocket && name == soReuseaddr:
		v = boolInt(so.GetReuseAddress())
	case level == solSocket && name == soReuseport:
		v = boolInt(so.GetReusePort())
	case level == solSocket && name == soKeepalive:
		v = boolInt(so.GetKeepAlive())
	case level == solSocket && name == soBroadcast:
		v = boolInt(so.GetBroadcast())
	case level == solSocket && name == soSndbuf:
		v = int(so.GetSendBufferSize())
	case level == solSocket && name == soRcvbuf:
		v = int(so.GetReceiveBufferSize())
	case level == solSocket && name == soAcceptconn:
		v = boolInt(s.typ == sockStream && tcp.EndpointState(s.ep.State()) == tcp.StateListen)
	case level == solTCP && name == tcpNodelay && s.typ == sockStream:
		v = boolInt(!so.GetDelayOption())
	case level == solTCP && name == tcpMaxseg && s.typ == sockStream:
		v, _ = s.ep.GetSockOptInt(tcpip.MaxSegOption)
	case level == solIPv6 && name == ipv6Only && s.family == afInet6:
		v = boolInt(so.GetV6Only())
	case level == solTCP && name == tcpQuickack && s.typ == sockStream:
		v = boolInt(so.GetQuickAck())
	case level == solIPv6 && name == ipv6RecvHoplimit && s.family == afInet6:
		v = boolInt(s.hopNames().now)
	case level == solIPv6 && name == ipv6OldHoplimit && s.family == afInet6:
		v = boolInt(s.hopNames().old)
	case level == solIPv6 && name == ipv6RecvTclass && s.family == afInet6:
		v = boolInt(so.GetReceiveTClass())
	case level == solIPv6 && name == ipv6Tclass && s.family == afInet6:
		v, _ = s.ep.GetSockOptInt(tcpip.IPv6TrafficClassOption)
	case level == solIPv6 && name == ipv6UnicastHops && s.family == afInet6:
		v, _ = s.ep.GetSockOptInt(tcpip.IPv6HopLimitOption)
		if v < 0 {
			v = 64 // the default, as Linux reports it
		}
	default:
		return nil, -int64(syscall.ENOPROTOOPT)
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return b[:], 0
}

func (s *inetSock) setOption(level, name uint64, v uint32) int64 {
	if s.isMulticastOption(level, name) { // inetmcast.go
		return s.setMulticast(name, v)
	}
	if e, kept := s.setKeptOption(level, name, v); kept { // inetgroups.go (W45-S04)
		return e
	}
	if e, info := s.setInfoOption(level, name, v); info { // inetinfo.go (W48-S05)
		return e
	}
	if e, more := s.setMoreOption(level, name, v); more { // inetmore.go (W45-S04)
		return e
	}
	so := s.ep.SocketOptions()
	var err tcpip.Error
	switch {
	case level == solSocket && name == soReuseaddr:
		so.SetReuseAddress(v != 0)
	case level == solSocket && name == soReuseport:
		so.SetReusePort(v != 0)
	case level == solSocket && name == soKeepalive:
		so.SetKeepAlive(v != 0)
	case level == solSocket && name == soBroadcast:
		so.SetBroadcast(v != 0)
	case level == solSocket && name == soSndbuf:
		_, hi := so.SendBufferLimits() // Linux keeps twice what was asked, within its limits (W45-S04: INT_MAX read back negative)
		so.SetSendBufferSize(min(max(2*int64(v), linuxMinSndbuf), hi), true)
	case level == solSocket && name == soRcvbuf:
		_, hi := so.ReceiveBufferLimits()
		so.SetReceiveBufferSize(min(max(2*int64(v), linuxMinRcvbuf), hi), true)
	case level == solTCP && name == tcpNodelay && s.typ == sockStream:
		so.SetDelayOption(v == 0)
	case level == solTCP && name == tcpMaxseg && s.typ == sockStream: // W41-S09: pasta clamps its sockets
		err = s.ep.SetSockOptInt(tcpip.MaxSegOption, int(int32(v)))
	case level == solTCP && name == tcpKeepidle && s.typ == sockStream:
		o := tcpip.KeepaliveIdleOption(time.Duration(v) * time.Second)
		err = s.ep.SetSockOpt(&o)
	case level == solTCP && name == tcpKeepintvl && s.typ == sockStream:
		o := tcpip.KeepaliveIntervalOption(time.Duration(v) * time.Second)
		err = s.ep.SetSockOpt(&o)
	case level == solTCP && name == tcpKeepcnt && s.typ == sockStream:
		err = s.ep.SetSockOptInt(tcpip.KeepaliveCountOption, int(v))
	case level == solIPv6 && name == ipv6Only && s.family == afInet6:
		if a, e := s.ep.GetLocalAddress(); e == nil && a.Port != 0 {
			return -int64(syscall.EINVAL) // W48-S05: as Linux, not once bound
		}
		so.SetV6Only(v != 0)
	case level == solTCP && name == tcpQuickack && s.typ == sockStream: // W29-S04
		so.SetQuickAck(v != 0)
	case level == solIPv6 && (name == ipv6RecvHoplimit || name == ipv6OldHoplimit) && s.family == afInet6:
		s.setHop(name, v != 0)
	case level == solIPv6 && name == ipv6RecvTclass && s.family == afInet6:
		so.SetReceiveTClass(v != 0)
	case level == solIPv6 && name == ipv6Tclass && s.family == afInet6:
		if int32(v) < -1 || int32(v) > 255 {
			return -int64(syscall.EINVAL)
		}
		err = s.ep.SetSockOptInt(tcpip.IPv6TrafficClassOption, int(max(int32(v), 0)))
	case level == solIPv6 && name == ipv6UnicastHops && s.family == afInet6:
		if int32(v) < -1 || int32(v) > 255 {
			return -int64(syscall.EINVAL)
		}
		err = s.ep.SetSockOptInt(tcpip.IPv6HopLimitOption, int(int32(v)))
	case s.typ == sockRaw && (level == solIP && name == ipMulticastTTL || level == solICMPv6 && name == icmp6Filter ||
		level == solRaw && name == ipv6Checksum || level == solIPv6 && name == ipv6Hoplimit):
		// accepted, not kept: busybox ping and ping6 set them; replies are
		// matched by their identifier anyway
	default:
		return -int64(syscall.ENOPROTOOPT)
	}
	if err != nil {
		return inetErrno(err)
	}
	return 0
}
