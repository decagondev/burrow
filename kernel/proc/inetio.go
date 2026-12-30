package proc

// inetio.go - sending and receiving with addresses on AF_INET and AF_INET6
// sockets (W17-S03). Never sees an AF_UNIX socket: inetFD (inetcalls.go)
// tells them apart. Docs: POSIX_COVERAGE.md.

import (
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
)

// inetSend sends b, to the address at toVA if there is one (datagrams;
// a stream ignores it, as Linux's TCP does). EPIPE raises SIGPIPE unless
// MSG_NOSIGNAL.
func (t *Thread) inetSend(s *inetSock, f *file, b []byte, flags, toVA, toLen uint64) int64 {
	return t.inetSendOpts(s, f, b, flags, toVA, toLen, tcpip.WriteOptions{})
}

// inetSendOpts is inetSend with sendmsg's control messages in opts (inetcmsg.go).
func (t *Thread) inetSendOpts(s *inetSock, f *file, b []byte, flags, toVA, toLen uint64, opts tcpip.WriteOptions) int64 {
	if toVA != 0 && s.typ != sockStream {
		to, _, e := t.p.inetAddr(s.family, toVA, toLen)
		if e < 0 {
			return e
		}
		s.groupRoute(&to) // a group with no route: inetgroups.go (W45-S04)
		opts.To = &to
	}
	n, err := s.send(b, opts, f.flags&oNonblock == 0 && flags&msgDontwait == 0, t.cancel())
	if err == syscall.EPIPE && flags&msgNosignal == 0 {
		t.send(sigPIPE, sigInfo{signo: sigPIPE, code: siKernel})
	}
	if err != nil {
		return errno(err)
	}
	return int64(n)
}

// inetRecv reads at most n bytes; MSG_WAITALL on a stream reads until n
// or the end. It returns the bytes, the datagram's whole length and where
// they came from.
func (t *Thread) inetRecv(s *inetSock, f *file, n, flags uint64) ([]byte, int, tcpip.FullAddress, int64) {
	b, total, from, _, e := t.inetRecvCM(s, f, n, flags)
	return b, total, from, e
}

// inetRecvCM is inetRecv with the datagram's control messages (W29-S04).
func (t *Thread) inetRecvCM(s *inetSock, f *file, n, flags uint64) ([]byte, int, tcpip.FullAddress, tcpip.ReceivableControlMessages, int64) {
	var from tcpip.FullAddress
	var cm tcpip.ReceivableControlMessages
	if flags&msgErrQueue != 0 { // BUG-0250: a queued error's datagram (inetrecverr.go)
		b, total, from, _, e := errQueued(s, n)
		return b, total, from, cm, e
	}
	if n == 0 && s.typ == sockStream { // Linux reads nothing and returns at once (W29-S03)
		from, _ = s.ep.GetRemoteAddress()
		return nil, 0, from, cm, 0
	}
	b := make([]byte, min(n, maxIO))
	opts := tcpip.ReadOptions{Peek: flags&msgPeek != 0, NeedRemoteAddr: s.typ != sockStream}
	block := f.flags&oNonblock == 0 && flags&msgDontwait == 0
	got, total := 0, 0
	if opts.Peek && s.typ == sockStream && flags&msgWaitall != 0 && block {
		if err := s.waitQueued(b, t.cancel()); err != nil {
			return nil, 0, from, cm, errno(err)
		}
		flags &^= msgWaitall // one look takes them all: a second would see the same bytes
	}
	for {
		res, err := s.recv(b[got:], opts, block, t.cancel())
		if err != nil && got == 0 {
			return nil, 0, from, cm, errno(err)
		}
		if got == 0 {
			from, cm = res.RemoteAddr, res.ControlMessages
		}
		got += res.Count
		total = max(total, res.Total)
		if err != nil || res.Count == 0 || s.typ != sockStream || flags&msgWaitall == 0 || got == len(b) {
			break
		}
	}
	if s.typ == sockStream {
		total = got
	}
	if from.Addr.Len() == 0 && s.typ == sockStream {
		from, _ = s.ep.GetRemoteAddress()
	}
	return b[:got], total, from, cm, 0
}
