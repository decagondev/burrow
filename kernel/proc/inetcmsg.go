package proc

// inetcmsg.go - control messages on inet sockets (W29-S04, RFC 3542): a
// receiver that set IPV6_RECVHOPLIMIT or IPV6_RECVTCLASS gets IPV6_HOPLIMIT
// and IPV6_TCLASS with each datagram, written as Linux's put_cmsg does
// (a message cut short is still written, its cmsg_len what fit, and
// MSG_CTRUNC set); a sender may give IPV6_HOPLIMIT and IPV6_TCLASS for one
// datagram. Other control messages to an inet socket are ignored, as
// before. Never keeps a msghdr's pointers past the call.
// Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const (
	ipv6UnicastHops  = 16
	ipv6OldHoplimit  = 8 // IPV6_2292HOPLIMIT: the option and its message (BUG-0287)
	ipv6RecvHoplimit = 51
	ipv6RecvTclass   = 66
	ipv6Tclass       = 67
	tcpQuickack      = 12
)

// putCmsg appends one control message to out, which may hold room more
// bytes, as Linux's put_cmsg: no room for a header sets ctrunc and writes
// nothing; a short one is cut, its cmsg_len what fit; room shrinks by the
// message's aligned size or all that was left.
func putCmsg(out []byte, room *uint64, level, typ uint32, data []byte) ([]byte, bool) {
	if *room < cmsgHdrBytes {
		return out, true
	}
	full := uint64(cmsgHdrBytes + len(data))
	n, ctrunc := full, false
	if *room < full {
		n, ctrunc = *room, true
	}
	var h [cmsgHdrBytes]byte
	binary.LittleEndian.PutUint64(h[0:], n)
	binary.LittleEndian.PutUint32(h[8:], level)
	binary.LittleEndian.PutUint32(h[12:], typ)
	out = append(out, h[:]...)
	out = append(out, data[:n-cmsgHdrBytes]...)
	step := min(cmsgAlign(full), *room) // never less than n
	for ; n < step; n++ {
		out = append(out, 0) // the padding, as zeros
	}
	*room -= step
	return out, ctrunc
}

func intData(v int32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return b[:]
}

// inetControl is recvmsg's control messages for one datagram in at most
// room bytes, in Linux's order: packet info (inetinfo.go, W48-S05; v6info
// for IPV6_RECVPKTINFO on an AF_INET6 socket), the hop limit, then the
// traffic class; the hop limit under each of the names hop asks for.
func inetControl(cm tcpip.ReceivableControlMessages, room uint64, v6info bool, hop hopNames) ([]byte, bool) {
	out, ctrunc := pktinfoControl(cm, v6info, nil, &room)
	put := func(typ uint32, v int32) {
		var c bool
		out, c = putCmsg(out, &room, solIPv6, typ, intData(v))
		ctrunc = ctrunc || c
	}
	if cm.HasHopLimit && hop.now {
		put(ipv6Hoplimit, int32(cm.HopLimit))
	}
	if cm.HasTClass {
		put(ipv6Tclass, int32(cm.TClass))
	}
	if cm.HasHopLimit && hop.old {
		put(ipv6OldHoplimit, int32(cm.HopLimit))
	}
	return out, ctrunc
}

// hopNames says which options asked for the hop limit: IPV6_RECVHOPLIMIT
// and RFC 2292's, which busybox's ping still sets (BUG-0287).
type hopNames struct{ now, old bool }

// setHop sets one of them; gVisor reports the limit while either is on.
func (s *inetSock) setHop(name uint64, on bool) {
	defer s.lock()()
	if name == ipv6OldHoplimit {
		s.hop.old = on
	} else {
		s.hop.now = on
	}
	s.ep.SocketOptions().SetReceiveHopLimit(s.hop.now || s.hop.old)
}

func (s *inetSock) hopNames() hopNames {
	defer s.lock()()
	return s.hop
}

// sendControl reads sendmsg's control messages for an inet socket: the
// hop limit into opts, and the traffic class (-1: the socket's) for this
// datagram, or -EINVAL for a value out of range or a short message.
func (p *Process) sendControl(va, n uint64, opts *tcpip.WriteOptions) (tclass int32, e int64) {
	tclass = -1
	if va == 0 || n == 0 {
		return tclass, 0
	}
	b := make([]byte, min(n, 64<<10))
	if err := p.mem.CopyIn(va, b); err != nil {
		return tclass, errno(err)
	}
	le := binary.LittleEndian
	for o := uint64(0); o+cmsgHdrBytes <= uint64(len(b)); {
		l := le.Uint64(b[o:])
		if l < cmsgHdrBytes || o+l > uint64(len(b)) {
			return tclass, -int64(syscall.EINVAL)
		}
		level, typ, data := le.Uint32(b[o+8:]), le.Uint32(b[o+12:]), b[o+cmsgHdrBytes:o+l]
		if level == solIPv6 && (typ == ipv6Hoplimit || typ == ipv6Tclass) {
			if len(data) != 4 {
				return tclass, -int64(syscall.EINVAL)
			}
			v := int32(le.Uint32(data))
			if v < -1 || v > 255 {
				return tclass, -int64(syscall.EINVAL)
			}
			switch {
			case typ == ipv6Tclass:
				tclass = v
			case v >= 0:
				opts.ControlMessages.HasHopLimit, opts.ControlMessages.HopLimit = true, uint8(v)
			}
		}
		o += cmsgAlign(l)
	}
	return tclass, 0
}

// inetSendmsg is sendmsg on an inet socket: the control messages, then
// the bytes; a traffic class given for this datagram is the socket's while
// it is sent.
func (t *Thread) inetSendmsg(s *inetSock, f *file, all []byte, flags uint64, h msghdr) int64 {
	var opts tcpip.WriteOptions
	tclass, e := t.p.sendControl(h.control, h.controllen, &opts)
	if e < 0 || s.family != afInet6 || s.typ == sockStream {
		if e < 0 {
			return e
		}
		return t.inetSend(s, f, all, flags, h.name, h.namelen)
	}
	if tclass >= 0 {
		old, _ := s.ep.GetSockOptInt(tcpip.IPv6TrafficClassOption)
		s.ep.SetSockOptInt(tcpip.IPv6TrafficClassOption, int(tclass))
		defer s.ep.SetSockOptInt(tcpip.IPv6TrafficClassOption, old)
	}
	return t.inetSendOpts(s, f, all, flags, h.name, h.namelen, opts)
}
