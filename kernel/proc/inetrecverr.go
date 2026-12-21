package proc

// inetrecverr.go - an inet socket's error queue (W52-S06, BUG-0250): with
// IP_RECVERR or IPV6_RECVERR set (inetinfo.go) gVisor queues each ICMP
// error a datagram met, and recvmsg with MSG_ERRQUEUE takes the oldest, as
// Linux's: the datagram's payload, its destination as msg_name, an
// IP_RECVERR or IPV6_RECVERR message (struct sock_extended_err, then the
// offender's address) and MSG_ERRQUEUE in msg_flags; EAGAIN with none,
// never waiting. pasta, rootless podman's network, reads it after each
// EPOLLERR and crashes when the queue is empty though an ordinary read
// took the socket's error. Never keeps a user pointer past the call.
// Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

const sockExtendedErrBytes = 16 // struct sock_extended_err

// errQueued takes the oldest queued error and at most n bytes of its
// datagram's payload; recvfrom with MSG_ERRQUEUE gets just these.
func errQueued(s *inetSock, n uint64) ([]byte, int, tcpip.FullAddress, *tcpip.SockError, int64) {
	se := s.ep.SocketOptions().DequeueErr()
	if se == nil {
		return nil, 0, tcpip.FullAddress{}, nil, -int64(syscall.EAGAIN)
	}
	var payload []byte
	if se.Payload != nil {
		payload = se.Payload.AsSlice()
	}
	b := payload[:min(uint64(len(payload)), n, maxIO)]
	return b, len(payload), se.Dst, se, 0
}

// recvErrControl is the error's IP_RECVERR (IPv4) or IPV6_RECVERR message.
func recvErrControl(se *tcpip.SockError, room uint64) ([]byte, bool) {
	level, typ, family := uint32(solIP), uint32(ipRecvErr), afInet
	if se.NetProto == header.IPv6ProtocolNumber {
		level, typ, family = solIPv6, ipv6RecvErr, afInet6
	}
	ee := make([]byte, sockExtendedErrBytes)
	binary.LittleEndian.PutUint32(ee, uint32(-inetErrno(se.Err)))
	if c := se.Cause; c != nil {
		ee[4], ee[5], ee[6] = uint8(c.Origin()), c.Type(), c.Code()
		binary.LittleEndian.PutUint32(ee[8:], c.Info())
	}
	data := append(ee, inetSockaddr(family, se.Offender)...)
	return putCmsg(nil, &room, level, typ, data)
}

// inetRecvErr is recvmsg with MSG_ERRQUEUE on an inet socket.
func (t *Thread) inetRecvErr(s *inetSock, a [6]uint64, h msghdr, raw []byte, iov [][2]uint64, n uint64) int64 {
	p := t.p
	b, total, dst, se, e := errQueued(s, n)
	if e < 0 {
		return e
	}
	ctl, ctrunc := recvErrControl(se, h.controllen)
	if err := p.mem.CopyOut(h.control, ctl); err != nil && len(ctl) > 0 {
		return errno(err)
	}
	rest := b
	for _, v := range iov {
		k := min(uint64(len(rest)), v[1])
		if err := p.mem.CopyOut(v[0], rest[:k]); err != nil {
			return errno(err)
		}
		rest = rest[k:]
	}
	if h.name != 0 {
		if e := p.putAddr(inetSockaddr(s.family, dst), h.name, a[1]+8); e < 0 {
			return e
		}
	}
	flags := uint32(msgErrQueue)
	if total > len(b) {
		flags |= msgTrunc
	}
	if ctrunc {
		flags |= msgCtrunc
	}
	binary.LittleEndian.PutUint64(raw[40:], uint64(len(ctl)))
	binary.LittleEndian.PutUint32(raw[48:], flags)
	if err := p.mem.CopyOut(a[1]+40, raw[40:]); err != nil {
		return errno(err)
	}
	return int64(len(b))
}
