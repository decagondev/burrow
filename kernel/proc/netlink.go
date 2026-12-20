package proc

// netlink.go - AF_NETLINK sockets of protocol NETLINK_ROUTE (W29-S04;
// NETLINK_NETFILTER's are nfsock.go's since W41-S06): what
// musl's if_nameindex and getifaddrs ask (an RTM_GETLINK dump, then an
// RTM_GETADDR dump; netlinkmsg.go writes them from the network stack's
// interfaces). A request is answered while it is sent, so a recv with
// MSG_DONTWAIT right after finds the answer, as on Linux; each answer is
// one datagram. No multicast groups and no changes: everything else is
// NLMSG_ERROR EOPNOTSUPP (since W42-S02 a socket may join rtnetlink's
// link, address and route groups, rtnlnotify.go). Also SIOCGIFINDEX and SIOCGIFNAME on any socket
// (if_nametoindex and if_indextoname). Since W41-S07 a socket reads and
// changes the network namespace it was made in, and rtnlview.go answers
// more of rtnetlink. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io/fs"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const (
	afNetlink    = 16
	netlinkRoute = 0
	solNetlink   = 270
	siocgifname  = 0x8910
	siocgifindex = 0x8933
	ifNameBytes  = 16 // IFNAMSIZ
)

type netlinkSock struct {
	sys    *System
	p      *Process // its maker (W39-S06)
	ns     *netNS   // W41-S07: the namespace it was made in, which it reads and changes, as Linux's
	mu     sync.Mutex
	queue  [][]byte
	more   chan struct{} // closed when an answer is queued
	pid    atomic.Uint32 // its port id: the process's pid, or the one bind asked for (BUG-0227)
	proto  int           // netlinkRoute, or netlinkNetfilter (nfsock.go, W41-S06)
	groups atomic.Uint32 // W42-S02: the multicast groups it hears (rtnlnotify.go)
}

// netlinkSocket is socket(AF_NETLINK, SOCK_RAW or SOCK_DGRAM, NETLINK_ROUTE).
func (p *Process) netlinkSocket(ns *netNS, a [6]uint64) int64 {
	typ := int(a[1]) &^ (sockNonblock | sockCloexec)
	if typ != sockRaw && typ != sockDgram {
		return -int64(syscall.ESOCKTNOSUPPORT)
	}
	if a[2] != netlinkRoute && a[2] != netlinkNetfilter {
		return -int64(syscall.EPROTONOSUPPORT)
	}
	s := &netlinkSock{sys: p.sys, p: p, ns: ns, more: make(chan struct{}), proto: int(a[2])}
	s.pid.Store(uint32(p.PID))
	s.ns.enter() // the socket keeps its namespace, as Linux's
	f := newFile(s, nil)
	f.flags = oRDWR
	if a[1]&sockNonblock != 0 {
		f.flags |= oNonblock
	}
	n, err := p.fds.add(f, 0, a[1]&sockCloexec != 0)
	if err != nil {
		f.unref()
		return errno(err)
	}
	return int64(n)
}

// netlinkFD is fd's netlink socket and description, if fd is one.
func (p *Process) netlinkFD(fd uint64) (*netlinkSock, *file) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, nil
	}
	s, is := f.f.(*netlinkSock)
	if !is {
		return nil, nil
	}
	return s, f
}

// nics is every interface of the network stack, in index order.
func (s *netlinkSock) nics() []nicView {
	st := s.ns.stack() // W41-S07: the socket's own namespace
	if st == nil {
		return nil
	}
	var out []nicView
	for id, info := range st.NICInfo() {
		n := nicView{index: int32(id), name: info.Name, mac: []byte(info.LinkAddress), mtu: info.MTU,
			up: info.Flags.Running, loopback: info.Flags.Loopback, carrier: true} // BUG-0139: not Flags.Up, always true
		if s.ns == s.sys.rootNet() && s.sys.cards != nil {
			if up, ok := s.sys.cards.CardLink(info.Name); ok {
				n.carrier = up // W42-S02: a card without a link is up but not running
			}
		}
		s.ns.describe(&n) // W41-S07: kind, peer and master (rtnlview.go)
		for _, pa := range info.ProtocolAddresses {
			fam := afInet
			if pa.AddressWithPrefix.Address.Len() == 16 {
				fam = afInet6
			}
			n.addrs = append(n.addrs, addrView{family: fam, prefix: pa.AddressWithPrefix.PrefixLen,
				ip: pa.AddressWithPrefix.Address.AsSlice()})
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b nicView) int { return int(a.index - b.index) })
	return out
}

// WriteCancel takes one datagram of requests and queues the answers.
func (s *netlinkSock) WriteCancel(b []byte, _ <-chan struct{}) (int, error) {
	var answers [][]byte
	if s.proto == netlinkNetfilter {
		var err error
		if answers, err = s.nfAnswer(b); err != nil {
			return 0, err
		}
	} else {
		answers = nlAnswer(b, nlView{nics: s.nics(), routes: s.routes()}, s.pid.Load(), s.change)
	}
	s.mu.Lock()
	s.queue = append(s.queue, answers...)
	if len(answers) > 0 {
		close(s.more)
		s.more = make(chan struct{})
	}
	s.mu.Unlock()
	return len(b), nil
}

// recv takes the next answer: at most len(b) of it (the rest is lost, as
// a datagram's), its whole length, or EAGAIN unless block.
func (s *netlinkSock) recv(b []byte, peek, block bool, cancel <-chan struct{}) (int, int, error) {
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			d := s.queue[0]
			if !peek {
				s.queue = s.queue[1:]
			}
			s.mu.Unlock()
			return copy(b, d), len(d), nil
		}
		more := s.more
		s.mu.Unlock()
		if !block {
			return 0, 0, syscall.EAGAIN
		}
		select {
		case <-more:
		case <-cancel:
			return 0, 0, syscall.EINTR
		}
	}
}

func (s *netlinkSock) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	n, _, err := s.recv(b, false, true, cancel)
	return n, err
}

func (s *netlinkSock) Read(b []byte) (int, error)  { return s.ReadCancel(b, nil) }
func (s *netlinkSock) Write(b []byte) (int, error) { return s.WriteCancel(b, nil) }
func (s *netlinkSock) Stat() (fs.FileInfo, error)  { return sockInfo{}, nil }
func (s *netlinkSock) Close() error                { s.listen(0); s.ns.leave(); return nil }

// Poll: readable with an answer queued, always writable.
func (s *netlinkSock) Poll() (int16, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev := int16(pollOut)
	if len(s.queue) > 0 {
		ev |= pollIn
	}
	return ev, s.more
}

// sockaddr_nl {family, pad, pid, groups}: the kernel's (pid 0) or s's own.
func nlSockaddr(pid uint32) []byte {
	b := binary.LittleEndian.AppendUint16(nil, afNetlink)
	b = append(b, 0, 0)
	b = binary.LittleEndian.AppendUint32(b, pid)
	return binary.LittleEndian.AppendUint32(b, 0)
}

func (s *netlinkSock) option(level, name uint64) ([]byte, int64) {
	v := 0
	switch {
	case level == solSocket && name == soType:
		v = sockRaw
	case level == solSocket && name == soDomain:
		v = afNetlink
	case level == solSocket && name == soProtocol:
		v = s.proto
	case level == solSocket && (name == soSndbuf || name == soRcvbuf):
		v = 212992
	case level == solSocket && name == soError:
	default:
		return nil, -int64(syscall.ENOPROTOOPT)
	}
	return binary.LittleEndian.AppendUint32(nil, uint32(v)), 0
}

// setOption: buffer sizes and netlink's other options are accepted, not
// kept; NETLINK_ADD_MEMBERSHIP and NETLINK_DROP_MEMBERSHIP join and leave
// a group (W42-S02).
func (s *netlinkSock) setOption(level, name uint64, v uint32) int64 {
	if level == solNetlink && (name == netlinkAddMembership || name == netlinkDropMembership) {
		if v == 0 || v > 32 {
			return -int64(syscall.EINVAL)
		}
		g := s.groups.Load()
		if name == netlinkAddMembership {
			s.listen(g | 1<<(v-1))
		} else {
			s.listen(g &^ (1 << (v - 1)))
		}
		return 0
	}
	if level == solSocket || level == solNetlink {
		return 0
	}
	return -int64(syscall.ENOPROTOOPT)
}

// ifIoctl answers SIOCGIFINDEX and SIOCGIFNAME on any socket: a struct
// ifreq's name and index (handled false: not one of them).
func (p *Process) ifIoctl(f *file, req, arg uint64) (int64, bool) {
	if req != siocgifindex && req != siocgifname && req != siocgifflags && req != siocsifflags && req != siocgiftxqlen && !isIfAddrIoctl(req) {
		return 0, false
	}
	switch f.f.(type) {
	case *sockEnd, *inetSock, *netlinkSock:
	default:
		return -int64(syscall.ENOTTY), true
	}
	if req == siocgifconf { // W45-S04 (ifconf.go): a struct ifconf, not an ifreq
		if st := p.network(); st != nil {
			return p.ifConf(st, arg), true
		}
		return -int64(syscall.ENODEV), true
	}
	var ifr [ifNameBytes + 4]byte
	if err := p.mem.CopyIn(arg, ifr[:]); err != nil {
		return -int64(syscall.EFAULT), true
	}
	st := p.network()
	if st == nil {
		return -int64(syscall.ENODEV), true
	}
	want := int32(binary.LittleEndian.Uint32(ifr[ifNameBytes:]))
	name := string(ifr[:ifNameBytes])
	if i := slices.Index(ifr[:ifNameBytes], 0); i >= 0 {
		name = string(ifr[:i])
	}
	if req == siocgifflags || req == siocsifflags { // W39-S06 (netlinkset.go)
		return p.flagsIoctlNIC(st, req, name, arg), true
	}
	if isIfAddrIoctl(req) { // W45-S04 (ifconf.go)
		return p.ifAddrIoctl(st, req, name, arg), true
	}
	if req == siocgiftxqlen { // W39-S07: busybox's ip addr; Linux's default queue
		if _, ok := nicNamed(st, name, 0); !ok {
			return -int64(syscall.ENODEV), true
		}
		return errno(p.mem.CopyOut(arg+ifNameBytes, binary.LittleEndian.AppendUint32(nil, 1000))), true
	}
	for id, info := range st.NICInfo() {
		if req == siocgifindex && info.Name == name {
			binary.LittleEndian.PutUint32(ifr[ifNameBytes:], uint32(id))
			return errno(p.mem.CopyOut(arg+ifNameBytes, ifr[ifNameBytes:])), true
		}
		if req == siocgifname && tcpip.NICID(want) == id && want > 0 {
			var out [ifNameBytes]byte
			copy(out[:ifNameBytes-1], info.Name)
			return errno(p.mem.CopyOut(arg, out[:])), true
		}
	}
	return -int64(syscall.ENODEV), true
}
