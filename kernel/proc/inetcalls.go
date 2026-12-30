package proc

// inetcalls.go - the socket calls on AF_INET and AF_INET6 sockets
// (W17-S03): socket, bind, listen, connect (EINPROGRESS without blocking,
// the outcome then in SO_ERROR), accept, the names, shutdown, and sending
// and receiving with addresses. Each Unix socket call starts by asking
// inetFD whether the descriptor is an inet socket and comes here if so.
// Docs: POSIX_COVERAGE.md.

import (
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"

	"burrow/kernel/landlock"
)

// inetFD is fd's inet socket and description, if fd is one.
func (p *Process) inetFD(fd uint64) (*inetSock, *file) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, nil
	}
	s, isInet := f.f.(*inetSock)
	if !isInet {
		return nil, nil
	}
	return s, f
}

// inetSocket is socket(AF_INET or AF_INET6, type, protocol).
func (p *Process) inetSocket(ns *netNS, a [6]uint64) int64 {
	st := ns.stack() // W39-S06: the caller's network namespace (W41-S07: its thread's)
	if st == nil {
		return -int64(syscall.EAFNOSUPPORT)
	}
	typ := int(a[1]) &^ (sockNonblock | sockCloexec)
	if typ != sockStream && typ != sockDgram && typ != sockRaw {
		return -int64(syscall.ESOCKTNOSUPPORT)
	}
	if c := p.Cred(); typ == sockRaw && !c.nsCapable(ns.owner, capNetRaw) { // W41-S08: in the network namespace's owner
		return -int64(syscall.EPERM) // W38-S01; ping sockets (SOCK_DGRAM) stay open to everyone
	}
	s, e := newInetSock(st, int(a[0]), typ, int(a[2]))
	if e < 0 {
		return e
	}
	return p.installSock(s, a[1])
}

// installSock gives a new socket a descriptor, with SOCK_NONBLOCK and
// SOCK_CLOEXEC from flags.
func (p *Process) installSock(s *inetSock, flags uint64) int64 {
	f := newFile(s, nil)
	f.flags = oRDWR
	if flags&sockNonblock != 0 {
		f.flags |= oNonblock
	}
	n, err := p.fds.add(f, 0, flags&sockCloexec != 0)
	if err != nil {
		f.unref()
		return errno(err)
	}
	return int64(n)
}

// privilegedPorts is Linux's ip_unprivileged_port_start: below it, bind
// wants CAP_NET_BIND_SERVICE.
const privilegedPorts = 1024

func (p *Process) inetBind(s *inetSock, va, n uint64) int64 {
	addr, unspec, e := p.inetAddr(s.family, va, n)
	switch {
	case e < 0:
		return e
	case unspec: // BUG-0329: an AF_INET socket takes it for 0.0.0.0, as Linux for old programs
		if addr, e = p.anyAddr(s.family, va, n); e < 0 {
			return e
		}
	}
	if c := p.Cred(); addr.Port != 0 && addr.Port < privilegedPorts && !c.nsCapable(p.netNS().owner, capNetBindService) {
		return -int64(syscall.EACCES) // BUG-0088; CAP_NET_BIND_SERVICE since W38-S01
	}
	if s.typ == sockStream && !p.llPort(addr.Port, landlock.BindTCP) { // W38-S03
		return -int64(syscall.EACCES)
	}
	if err := s.ep.Bind(addr); err != nil {
		return inetErrno(err)
	}
	if s.family == afInet6 && boundV6Only(addr.Addr) { // W48-S05
		s.ep.SocketOptions().SetV6Only(true)
	}
	return 0
}

// boundV6Only says whether binding an AF_INET6 socket to a makes it
// IPv6-only, as Linux's __inet6_bind does for any address but :: and the
// IPv4-mapped ones: IPV6_V6ONLY then reads 1 (.NET's DualMode).
func boundV6Only(a tcpip.Address) bool {
	if a.Len() != 16 || a.Unspecified() {
		return false
	}
	b := a.As16()
	mapped := [12]byte{10: 0xff, 11: 0xff}
	return [12]byte(b[:12]) != mapped
}

func (s *inetSock) listen(backlog uint64) int64 {
	if s.typ != sockStream {
		return -int64(syscall.EOPNOTSUPP)
	}
	// one more than the backlog, as Linux's sk_acceptq_is_full lets in; a
	// negative one is a very large one (BUG-0324: 0 and -1 took nobody)
	err := s.ep.Listen(int(min(uint32(backlog), somaxconn)) + 1)
	if _, isState := err.(*tcpip.ErrInvalidEndpointState); isState && tcp.EndpointState(s.ep.State()) == tcp.StateListen {
		return 0 // listening, with more waiting than the new backlog: they stay
	}
	if err != nil {
		return inetErrno(err)
	}
	return 0
}

// inetConnect starts a connection; blocking, it waits for the outcome.
func (t *Thread) inetConnect(s *inetSock, f *file, va, n uint64) int64 {
	addr, unspec, e := t.p.inetAddr(s.family, va, n)
	switch {
	case e < 0:
		return e
	case unspec && s.typ != sockStream:
		s.ep.Disconnect()
		return 0
	case unspec: // W48-S05: TCP's abortive disconnect (inetinfo.go)
		return s.disconnect()
	case s.typ == sockStream && s.unroutableTCP(addr.Addr): // W48-S05 (inetinfo.go)
		return -int64(syscall.ENETUNREACH)
	case s.typ == sockStream && !t.p.llPort(addr.Port, landlock.ConnectTCP): // W38-S03
		return -int64(syscall.EACCES)
	}
	err := s.ep.Connect(addr)
	switch err.(type) {
	case nil:
		return 0
	case *tcpip.ErrConnectStarted:
	case *tcpip.ErrAlreadyConnecting:
		return -int64(syscall.EALREADY)
	default:
		return inetErrno(err)
	}
	if f.flags&oNonblock != 0 {
		return -int64(syscall.EINPROGRESS)
	}
	dl := s.sndDeadline() // SO_SNDTIMEO (sockwait.go, W48-S05)
	defer dl.stop()
	for {
		ch := s.next()
		if s.ep.Readiness(waiter.WritableEvents|waiter.EventErr|waiter.EventHUp) != 0 {
			break
		}
		if err := waitTimed(ch, true, t.cancel(), dl); err == syscall.EAGAIN {
			return -int64(syscall.EINPROGRESS)
		} else if err != nil {
			return errno(err)
		}
	}
	if err := s.ep.LastError(); err != nil {
		return inetErrno(err)
	}
	return 0
}

// inetAccept takes a connection off the listener's queue.
func (t *Thread) inetAccept(s *inetSock, f *file, flags, addrVA, lenVA uint64) int64 {
	if flags&^(sockNonblock|sockCloexec) != 0 {
		return -int64(syscall.EINVAL)
	}
	var peer tcpip.FullAddress
	dl := s.rcvDeadline() // SO_RCVTIMEO (sockwait.go, W48-S05)
	defer dl.stop()
	for {
		ch := s.next()
		ep, wq, err := s.ep.Accept(&peer)
		if err == nil {
			ns := &inetSock{family: s.family, typ: s.typ, proto: s.proto, ep: ep, wq: wq, changed: make(chan struct{}), st: s.st}
			ns.entry = waiter.NewFunctionEntry(allEvents, func(waiter.EventMask) { ns.wake() })
			wq.EventRegister(&ns.entry)
			fd := t.p.installSock(ns, flags)
			if fd >= 0 {
				if e := t.p.putAddr(inetSockaddr(s.family, peer), addrVA, lenVA); e < 0 {
					t.p.fds.close(uint64(fd)) // as Linux: no descriptor nobody knows of (BUG-0324)
					return e
				}
			}
			return fd
		}
		if _, wb := err.(*tcpip.ErrWouldBlock); !wb {
			return inetErrno(err)
		}
		if err := waitTimed(ch, f.flags&oNonblock == 0, t.cancel(), dl); err != nil {
			return errno(err)
		}
	}
}

// inetName writes the local (peer false) or remote address of s.
func (p *Process) inetName(s *inetSock, peer bool, va, lenVA uint64) int64 {
	get := s.ep.GetLocalAddress
	if peer {
		get = s.ep.GetRemoteAddress
	}
	a, err := get()
	if err != nil {
		return inetErrno(err)
	}
	return p.putAddr(inetSockaddr(s.family, a), va, lenVA)
}

// waitQueued waits until as many bytes as b holds are queued on a stream,
// or no more can come: MSG_PEEK with MSG_WAITALL (BUG-0324: it returned the
// first bytes over and over).
func (s *inetSock) waitQueued(b []byte, cancel <-chan struct{}) error {
	dl := s.rcvDeadline()
	defer dl.stop()
	for {
		ch := s.next()
		var seen countWriter
		s.ep.Read(&tcpip.LimitedWriter{W: &seen, N: int64(len(b))}, tcpip.ReadOptions{Peek: true})
		if int(seen) >= len(b) || s.ep.Readiness(waiter.EventRdHUp|waiter.EventHUp|waiter.EventErr) != 0 {
			return nil
		}
		if err := waitTimed(ch, true, cancel, dl); err == syscall.EINTR && seen == 0 {
			return err
		} else if err != nil {
			return nil // what is there
		}
	}
}

type countWriter int

func (c *countWriter) Write(b []byte) (int, error) { *c += countWriter(len(b)); return len(b), nil }

func (s *inetSock) shutdown(how uint64) int64 {
	flags := map[uint64]tcpip.ShutdownFlags{0: tcpip.ShutdownRead, 1: tcpip.ShutdownWrite,
		2: tcpip.ShutdownRead | tcpip.ShutdownWrite}[how]
	if flags == 0 {
		return -int64(syscall.EINVAL)
	}
	if err := s.ep.Shutdown(flags); err != nil {
		return inetErrno(err)
	}
	return 0
}
