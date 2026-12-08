package proc

// inetfilter.go - IP_MULTICAST_ALL 0 applied (W45-S04): a UDP socket that
// set it receives a group's datagrams only for groups it joined itself, as
// Linux's. gVisor delivers a datagram for a group to every socket bound to
// its port once any socket has joined the group on the interface, which
// is Linux's IP_MULTICAST_ALL 1, its default; Java sets 0 on every
// datagram socket, and its tests ran together saw each other's groups.
// The datagram's destination comes from gVisor's original-destination
// option, turned on when the socket sets 0 and never shown to the program
// (inetcmsg.go has no IP_RECVORIGDSTADDR). A datagram filtered out is
// consumed, even under MSG_PEEK. Never filters a unicast or broadcast
// datagram, nor by source (source-specific joins are ENOPROTOOPT).
// Docs: POSIX_COVERAGE.md (54, 55).

import (
	"io"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

// filterGroups turns on what unwanted needs (s.mu held, IP_MULTICAST_ALL 0).
func (s *inetSock) filterGroups() {
	if s.typ == sockDgram {
		s.ep.SocketOptions().SetReceiveOriginalDstAddress(true)
	}
}

// unwanted says whether the datagram res is for a group s did not join
// while it filters; one read under MSG_PEEK is consumed then.
func (s *inetSock) unwanted(res tcpip.ReadResult, peeked bool) bool {
	if s.typ != sockDgram || !res.ControlMessages.HasOriginalDstAddress {
		return false
	}
	dst := res.ControlMessages.OriginalDstAddress.Addr
	if dst.Len() == 16 && header.IsV4MappedAddress(dst) {
		dst = tcpip.AddrFrom4Slice(dst.AsSlice()[12:])
	}
	if !header.IsV4MulticastAddress(dst) && !header.IsV6MulticastAddress(dst) {
		return false
	}
	s.mu.Lock()
	keep := !s.noMcastAll
	for g := range s.groups {
		keep = keep || g.addr == dst
	}
	s.mu.Unlock()
	if keep {
		return false
	}
	if peeked {
		s.ep.Read(io.Discard, tcpip.ReadOptions{})
	}
	return true
}
