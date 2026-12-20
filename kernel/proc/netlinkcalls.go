package proc

// netlinkcalls.go - the socket calls on an AF_NETLINK socket (W29-S04):
// sendto and sendmsg give it requests, recvfrom and recvmsg take its
// answers (the sender is the kernel: port id 0), bind and getsockname name
// its port id. Each socket call asks netlinkFD first, as it asks inetFD.
// Never keeps a caller's pointers past the call. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

func (t *Thread) netlinkRecvBlocks(f *file, flags uint64) bool {
	return f.flags&oNonblock == 0 && flags&msgDontwait == 0
}

// recvfrom(fd, buf, len, flags, addr, addrlen *) on a netlink socket.
func (t *Thread) netlinkRecvfrom(s *netlinkSock, f *file, a [6]uint64) int64 {
	b := make([]byte, min(a[2], maxIO))
	n, total, err := s.recv(b, a[3]&msgPeek != 0, t.netlinkRecvBlocks(f, a[3]), t.cancel())
	if err != nil {
		return errno(err)
	}
	if err := t.p.mem.CopyOut(a[1], b[:n]); err != nil {
		return errno(err)
	}
	if e := t.p.putAddr(nlSockaddr(0), a[4], a[5]); e < 0 {
		return e
	}
	if a[3]&msgTrunc != 0 {
		return int64(total)
	}
	return int64(n)
}

// recvmsg on a netlink socket: the answer into the iovecs, no control messages.
func (t *Thread) netlinkRecvmsg(s *netlinkSock, f *file, a [6]uint64, h msghdr, raw []byte, iov [][2]uint64, room uint64) int64 {
	p := t.p
	b := make([]byte, min(room, maxIO))
	n, total, err := s.recv(b, a[2]&msgPeek != 0, t.netlinkRecvBlocks(f, a[2]), t.cancel())
	if err != nil {
		return errno(err)
	}
	rest := b[:n]
	for _, v := range iov {
		k := min(uint64(len(rest)), v[1])
		if err := p.mem.CopyOut(v[0], rest[:k]); err != nil {
			return errno(err)
		}
		rest = rest[k:]
	}
	if h.name != 0 {
		if e := p.putAddr(nlSockaddr(0), h.name, a[1]+8); e < 0 {
			return e
		}
	}
	flags := uint32(0)
	if total > n {
		flags |= msgTrunc
	}
	binary.LittleEndian.PutUint64(raw[40:], 0)
	binary.LittleEndian.PutUint32(raw[48:], flags)
	if err := p.mem.CopyOut(a[1]+40, raw[40:]); err != nil {
		return errno(err)
	}
	if a[2]&msgTrunc != 0 {
		return int64(total)
	}
	return int64(n)
}

// bind(fd, sockaddr_nl, len): the port id must be 0 or the process's;
// nl_groups are the groups it hears (W42-S02).
// netlinkConnect takes a peer that is the kernel (port 0), the only one a
// netlink socket here talks to (W41-S07: netavark connects before it sends).
func (p *Process) netlinkConnect(va, n uint64) int64 {
	if n < 12 {
		return -int64(syscall.EINVAL)
	}
	var b [12]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return errno(err)
	}
	switch {
	case binary.LittleEndian.Uint16(b[:]) != afNetlink:
		return -int64(syscall.EINVAL)
	case binary.LittleEndian.Uint32(b[4:]) != 0:
		return -int64(syscall.ECONNREFUSED)
	}
	return 0
}

func (p *Process) netlinkBind(s *netlinkSock, va, n uint64) int64 {
	if n < 12 {
		return -int64(syscall.EINVAL)
	}
	var b [12]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return errno(err)
	}
	if binary.LittleEndian.Uint16(b[:]) != afNetlink {
		return -int64(syscall.EINVAL)
	}
	// the port id asked for, as Linux binds it (bubblewrap asks for its pid
	// in its own pid namespace and matches the answers against it, BUG-0227);
	// 0 keeps the one the socket has
	if pid := binary.LittleEndian.Uint32(b[4:]); pid != 0 {
		s.pid.Store(pid)
	}
	s.listen(binary.LittleEndian.Uint32(b[8:])) // W42-S02: nl_groups, rtnlnotify.go
	return 0
}
