package proc

// sockconn.go - connect and accept for Unix sockets (W14-S07), and the
// name queries. connect builds the pair at once and queues the server end
// on the listener; accept hands it out as a new descriptor. A full queue
// makes connect wait (EAGAIN when non-blocking), as Linux's does. Lock
// order: the listener's, then the client's. Docs: POSIX_COVERAGE.md.

import (
	"io/fs"
	"syscall"
)

// connect(fd, addr, len).
func sysConnectFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if is, f := p.inetFD(a[0]); is != nil {
		return ok(t.inetConnect(is, f, a[1], a[2]))
	}
	if ns, _ := p.netlinkFD(a[0]); ns != nil { // W41-S07: netavark's netlink-sys
		return ok(p.netlinkConnect(a[1], a[2]))
	}
	s, f, e := p.socket(a[0])
	if e < 0 {
		return ok(e)
	}
	name, key, e := p.sockaddr(a[1], a[2], true)
	switch {
	case e < 0:
		return ok(e)
	case s.typ == sockDgram: // a default peer, not a connection (W23-S06)
		return ok(p.connectDgram(s, name, key))
	case name == "":
		return ok(-int64(syscall.EINVAL))
	}
	s.mu.Lock()
	connected, listening := s.pair() != nil, s.lis != nil
	s.mu.Unlock()
	switch {
	case connected:
		return ok(-int64(syscall.EISCONN))
	case listening:
		return ok(-int64(syscall.EINVAL))
	}
	if name[0] != 0 {
		if e := p.socketNode(key); e != 0 {
			return ok(e)
		}
		key = p.nodeKey(key) // BUG-0155
	}
	l := p.sys.names.lookup(key)
	if l == nil {
		return ok(-int64(syscall.ECONNREFUSED))
	}
	if name[0] == 0 && p.llScopedAbstract(l) { // W38-S03: an abstract name outside a scoped layer
		return ok(-int64(syscall.EPERM))
	}
	return ok(t.connectTo(s, l, f.flags&oNonblock == 0))
}

// socketNode checks a path name a client reaches: a socket node the
// caller may write (EACCES otherwise, BUG-0087: Linux's unix_find_bsd asks
// for MAY_WRITE; Node's test-net-pipe-connect-errors), ECONNREFUSED for
// another kind of file.
func (p *Process) socketNode(key string) int64 {
	st, err := fs.Stat(p.files(), key)
	switch {
	case err != nil:
		return errno(err)
	case st.Mode().Type() != fs.ModeSocket:
		return -int64(syscall.ECONNREFUSED)
	}
	if c := p.Cred(); !c.allows(st, mayWrite) {
		return -int64(syscall.EACCES)
	}
	return 0
}

// connectTo queues a new server end on listener l and joins s to it.
func (t *Thread) connectTo(s, l *sockEnd, block bool) int64 {
	dl := &callDeadline{d: s.sndTimeout()}
	defer dl.stop()
	for {
		l.mu.Lock()
		q := l.lis
		switch {
		case q == nil || q.shut:
			l.mu.Unlock()
			return -int64(syscall.ECONNREFUSED)
		case l.typ != s.typ:
			l.mu.Unlock()
			return -int64(syscall.EPROTOTYPE)
		}
		if len(q.pending) <= q.backlog {
			srv := newSockEnd(s.typ, s.sys)
			s.mu.Lock()
			srv.name, srv.peerName, srv.peerCred = l.name, s.name, t.p.peerCred()
			s.peerName, s.peerCred = l.name, q.cred
			join(s, srv)
			s.mu.Unlock()
			q.pending = append(q.pending, srv)
			q.notify()
			l.mu.Unlock()
			return 0
		}
		ch := q.changed
		l.mu.Unlock()
		if !block {
			return -int64(syscall.EAGAIN)
		}
		if err := waitTimed(ch, true, t.cancel(), dl); err != nil {
			return errno(err)
		}
	}
}

func sysAcceptFn(t *Thread, a [6]uint64) (int64, bool)  { return ok(t.accept(a[0], a[1], a[2], 0)) }
func sysAccept4Fn(t *Thread, a [6]uint64) (int64, bool) { return ok(t.accept(a[0], a[1], a[2], a[3])) }

// accept waits for a connection on listener fd and returns its descriptor;
// the client's address (usually unnamed) goes to addr.
func (t *Thread) accept(fd, addrVA, lenVA, flags uint64) int64 {
	p := t.p
	if is, f := p.inetFD(fd); is != nil {
		return t.inetAccept(is, f, flags, addrVA, lenVA)
	}
	if flags&^(sockNonblock|sockCloexec) != 0 {
		return -int64(syscall.EINVAL)
	}
	l, f, e := p.socket(fd)
	if e < 0 {
		return e
	}
	dl := &callDeadline{d: l.rcvTimeout()}
	defer dl.stop()
	var srv *sockEnd
	for srv == nil {
		l.mu.Lock()
		q := l.lis
		if q == nil {
			l.mu.Unlock()
			return -int64(syscall.EINVAL)
		}
		if len(q.pending) > 0 {
			srv, q.pending = q.pending[0], q.pending[1:]
			q.notify()
			l.mu.Unlock()
			break
		}
		if q.shut {
			l.mu.Unlock()
			return -int64(syscall.EINVAL)
		}
		ch := q.changed
		l.mu.Unlock()
		if err := waitTimed(ch, f.flags&oNonblock == 0, t.cancel(), dl); err != nil {
			return errno(err)
		}
	}
	nf := newFile(srv, nil)
	nf.flags = oRDWR
	if flags&sockNonblock != 0 {
		nf.flags |= oNonblock
	}
	n, err := p.fds.add(nf, 0, flags&sockCloexec != 0)
	if err != nil {
		nf.unref()
		return errno(err)
	}
	srv.mu.Lock()
	peer := srv.peerName
	srv.mu.Unlock()
	if e := p.putSockaddr(peer, addrVA, lenVA); e < 0 {
		p.fds.close(uint64(n)) // BUG-0324
		return e
	}
	return int64(n)
}

func sysGetsocknameFn(p *Process, a [6]uint64) (int64, bool) {
	if is, _ := p.inetFD(a[0]); is != nil {
		return ok(p.inetName(is, false, a[1], a[2]))
	}
	if ns, _ := p.netlinkFD(a[0]); ns != nil {
		return ok(p.putAddr(nlSockaddr(ns.pid.Load()), a[1], a[2]))
	}
	s, _, e := p.socket(a[0])
	if e < 0 {
		return ok(e)
	}
	s.mu.Lock()
	name := s.name
	s.mu.Unlock()
	return ok(p.putSockaddr(name, a[1], a[2]))
}

func sysGetpeernameFn(p *Process, a [6]uint64) (int64, bool) {
	if is, _ := p.inetFD(a[0]); is != nil {
		return ok(p.inetName(is, true, a[1], a[2]))
	}
	s, _, e := p.socket(a[0])
	if e < 0 {
		return ok(e)
	}
	s.mu.Lock()
	name, dest := s.peerName, s.dest
	s.mu.Unlock()
	if s.pair() == nil && dest == "" { // a datagram socket's default peer counts (BUG-0306)
		return ok(-int64(syscall.ENOTCONN))
	}
	return ok(p.putSockaddr(name, a[1], a[2]))
}
