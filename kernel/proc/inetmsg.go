package proc

// inetmsg.go - recvfrom and recvmsg on inet sockets (W17-S03): the bytes
// into the caller's buffers, the sender's address, MSG_TRUNC with a
// datagram's real length; since W29-S04 IPv6's hop limit and traffic class
// as control messages (inetcmsg.go). On a stream socket MSG_TRUNC takes the
// bytes and copies nothing, as Linux's tcp(7) (BUG-0225: passt discards
// what its guest acknowledged with recv(fd, NULL, n, MSG_TRUNC)).
// Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// network is the stack sockets are made on, or nil before it started.
func (s *System) network() *stack.Stack {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.net
}

// SetNetwork gives the system the kernel's TCP/IP stack (W17-S03); until
// then socket(AF_INET...) is EAFNOSUPPORT.
func (s *System) SetNetwork(st *stack.Stack) {
	s.mu.Lock()
	s.net = st
	s.mu.Unlock()
}

// recvfrom(fd, buf, len, flags, addr, addrlen *).
func (t *Thread) inetRecvfrom(s *inetSock, f *file, a [6]uint64) int64 {
	b, total, from, e := t.inetRecv(s, f, a[2], a[3])
	if e < 0 {
		return e
	}
	if discards(s, a[3]) {
		return int64(len(b))
	}
	if err := t.p.mem.CopyOut(a[1], b); err != nil {
		return errno(err)
	}
	if e := t.p.putAddr(inetSockaddr(s.family, from), a[4], a[5]); e < 0 {
		return e
	}
	if a[3]&msgTrunc != 0 {
		return int64(total)
	}
	return int64(len(b))
}

// discards: a stream socket's MSG_TRUNC, which reads and copies nothing.
func discards(s *inetSock, flags uint64) bool { return s.typ == sockStream && flags&msgTrunc != 0 }

// recvmsg(fd, msghdr, flags) with h, the msghdr's bytes raw, and its iovecs.
func (t *Thread) inetRecvmsg(s *inetSock, f *file, a [6]uint64, h msghdr, raw []byte, iov [][2]uint64, n uint64) int64 {
	p := t.p
	if a[2]&msgErrQueue != 0 { // BUG-0250
		return t.inetRecvErr(s, a, h, raw, iov, n)
	}
	b, total, from, cm, e := t.inetRecvCM(s, f, n, a[2])
	if e < 0 {
		return e
	}
	v6info := s.family == afInet6 && s.ep.SocketOptions().GetIPv6ReceivePacketInfo()
	ctl, ctrunc := inetControl(cm, h.controllen, v6info, s.hopNames()) // W29-S04: IPv6's hop limit and class; W48-S05: packet info
	if len(ctl) > 0 {
		if err := p.mem.CopyOut(h.control, ctl); err != nil {
			return errno(err)
		}
	}
	rest := b
	if discards(s, a[2]) {
		rest = nil
	}
	for _, v := range iov {
		k := min(uint64(len(rest)), v[1])
		if err := p.mem.CopyOut(v[0], rest[:k]); err != nil {
			return errno(err)
		}
		rest = rest[k:]
	}
	if h.name != 0 { // msg_namelen is the room in, the length out
		if e := p.putAddr(inetSockaddr(s.family, from), h.name, a[1]+8); e < 0 {
			return e
		}
	}
	flags := uint32(0)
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
	if a[2]&msgTrunc != 0 {
		return int64(total)
	}
	return int64(len(b))
}
