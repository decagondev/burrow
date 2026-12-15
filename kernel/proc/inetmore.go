package proc

// inetmore.go - the inet options Java's channels read back as well as set
// (W45-S04, OpenJDK's PrintSupportedOptions and AfterDisconnect read every
// option a channel supports): TCP_KEEPIDLE, TCP_KEEPINTVL and TCP_KEEPCNT
// read from gVisor (inetopts.go sets them), IP_MTU_DISCOVER and
// IPV6_MTU_DISCOVER (Java's IP_DONTFRAGMENT) kept by gVisor's endpoint, and
// SO_INCOMING_NAPI_ID, 0 as Linux's for a socket no NAPI context has
// delivered to (Burrow has none); TCP_USER_TIMEOUT in milliseconds, kept by
// gVisor's endpoint (BUG-0213, W49-S02: FreeRDP sets it on every
// connection). Never changes an option it does not name.
// Docs: POSIX_COVERAGE.md (54, 55).

import (
	"syscall"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const (
	ipMtuDiscover    = 10
	ipv6MtuDiscover  = 23
	soIncomingNapiID = 56
	tcpUserTimeout   = 18
	pmtudOmit        = 5 // Linux's largest IP_PMTUDISC_* value
)

// moreOption reads one of them; ok is false for any other option.
func (s *inetSock) moreOption(level, name uint64) (v int, ok bool) {
	switch {
	case level == solTCP && name == tcpKeepidle && s.typ == sockStream:
		var o tcpip.KeepaliveIdleOption
		s.ep.GetSockOpt(&o)
		return int(time.Duration(o) / time.Second), true
	case level == solTCP && name == tcpKeepintvl && s.typ == sockStream:
		var o tcpip.KeepaliveIntervalOption
		s.ep.GetSockOpt(&o)
		return int(time.Duration(o) / time.Second), true
	case level == solTCP && name == tcpKeepcnt && s.typ == sockStream:
		v, _ = s.ep.GetSockOptInt(tcpip.KeepaliveCountOption)
		return v, true
	case level == solTCP && name == tcpUserTimeout && s.typ == sockStream:
		var o tcpip.TCPUserTimeoutOption
		s.ep.GetSockOpt(&o)
		return int(time.Duration(o) / time.Millisecond), true
	case s.isMtuDiscover(level, name):
		v, _ = s.ep.GetSockOptInt(tcpip.MTUDiscoverOption)
		return v, true
	case level == solSocket && name == soIncomingNapiID:
		return 0, true
	}
	return 0, false
}

// setMoreOption sets one of them; ok is false for any other option.
func (s *inetSock) setMoreOption(level, name uint64, v uint32) (e int64, ok bool) {
	if level == solTCP && name == tcpUserTimeout && s.typ == sockStream {
		if int32(v) < 0 {
			return -int64(syscall.EINVAL), true
		}
		o := tcpip.TCPUserTimeoutOption(time.Duration(v) * time.Millisecond)
		if err := s.ep.SetSockOpt(&o); err != nil {
			return inetErrno(err), true
		}
		return 0, true
	}
	if !s.isMtuDiscover(level, name) {
		return 0, false
	}
	if v > pmtudOmit {
		return -int64(syscall.EINVAL), true
	}
	if v > uint32(tcpip.PMTUDiscoveryProbe) { // INTERFACE and OMIT: gVisor has no interface-MTU mode
		v = uint32(tcpip.PMTUDiscoveryDont)
	}
	if err := s.ep.SetSockOptInt(tcpip.MTUDiscoverOption, int(v)); err != nil {
		return inetErrno(err), true
	}
	return 0, true
}

// isMtuDiscover says whether (level, name) is s's path-MTU discovery option.
func (s *inetSock) isMtuDiscover(level, name uint64) bool {
	return level == solIP && name == ipMtuDiscover || level == solIPv6 && name == ipv6MtuDiscover && s.family == afInet6
}
