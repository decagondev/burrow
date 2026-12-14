package proc

// sockoptcalls.go - getsockopt and setsockopt (moved from sockcalls.go in
// W45-S04): a socket's option value is an int unless the option is a
// struct (SO_LINGER, the group memberships of inetgroups.go); at SOL_IP a
// value of one to three bytes is read as one unsigned byte, as Linux reads
// IP_MULTICAST_TTL and IP_MULTICAST_LOOP when Java passes a char. getsockopt
// writes at most the length asked for. Never interprets an option itself:
// each socket kind's option/setOption does. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

// getsockopt(fd, level, name, value, int *len).
func sysGetsockoptFn(p *Process, a [6]uint64) (int64, bool) {
	s, e := p.optioner(a[0])
	if e < 0 {
		return ok(e)
	}
	var l [4]byte
	if err := p.mem.CopyIn(a[4], l[:]); err != nil {
		return ok(errno(err))
	}
	n := int32(binary.LittleEndian.Uint32(l[:]))
	if n < 0 {
		return ok(-int64(syscall.EINVAL))
	}
	v, e := s.option(a[1], a[2])
	if e < 0 {
		return ok(e)
	}
	if a[1] == solSocket && a[2] == soPeercred && len(v) == ucredBytes { // W39-S03: the peer as p names it
		p.outPid(v)
	}
	k := min(int(n), len(v))
	if err := p.mem.CopyOut(a[3], v[:k]); err != nil {
		return ok(errno(err))
	}
	binary.LittleEndian.PutUint32(l[:], uint32(k))
	return ok(errno(p.mem.CopyOut(a[4], l[:])))
}

// setsockopt(fd, level, name, value, len).
func sysSetsockoptFn(p *Process, a [6]uint64) (int64, bool) {
	s, e := p.optioner(a[0])
	switch {
	case e < 0:
		return ok(e)
	case isTimeoutOption(a[1], a[2]): // a struct timeval (sockwait.go, W48-S05)
		b := make([]byte, min(a[4], timevalBytes))
		if err := p.mem.CopyIn(a[3], b); err != nil {
			return ok(errno(err))
		}
		return ok(setTimeout(s, a[2], b))
	case a[1] == solSocket && a[2] == soLinger: // a struct linger (inetlinger.go)
		return ok(p.setLinger(s, a[3], a[4]))
	case isGroupOption(a[1], a[2]): // a struct ip_mreq and the like (inetgroups.go, W45-S04)
		in, isInet := s.(*inetSock)
		if !isInet {
			return ok(-int64(syscall.ENOPROTOOPT))
		}
		b := make([]byte, min(a[4], 256))
		if err := p.mem.CopyIn(a[3], b); err != nil {
			return ok(errno(err))
		}
		return ok(in.setGroup(a[1], a[2], b))
	case a[1] == solIP && a[2] == ipOptions: // bytes, up to 40 (W48-S05, inetinfo.go)
		in, isInet := s.(*inetSock)
		if !isInet {
			return ok(-int64(syscall.ENOPROTOOPT))
		}
		if a[4] > ipOptionsMax {
			return ok(-int64(syscall.EINVAL))
		}
		b := make([]byte, a[4])
		if err := p.mem.CopyIn(a[3], b); err != nil {
			return ok(errno(err))
		}
		return ok(in.setIPOptions(b))
	case a[1] == solIP && a[2] == ipMulticastIf && a[4] >= 12: // a struct ip_mreqn (W48-S05, inetmcast.go)
		in, isInet := s.(*inetSock)
		if !isInet || !in.isMulticastOption(a[1], a[2]) {
			break
		}
		var b [12]byte
		if err := p.mem.CopyIn(a[3], b[:]); err != nil {
			return ok(errno(err))
		}
		return ok(in.setMulticastIfMreqn(b))
	case a[1] == solIP && a[4] >= 1 && a[4] < 4: // Linux reads one unsigned byte at SOL_IP (W45-S04: Java's IP_MULTICAST_TTL)
		var c [1]byte
		if err := p.mem.CopyIn(a[3], c[:]); err != nil {
			return ok(errno(err))
		}
		return ok(s.setOption(a[1], a[2], uint32(c[0])))
	case a[4] < 4:
		return ok(-int64(syscall.EINVAL))
	}
	var b [4]byte
	if err := p.mem.CopyIn(a[3], b[:]); err != nil {
		return ok(errno(err))
	}
	return ok(s.setOption(a[1], a[2], binary.LittleEndian.Uint32(b[:])))
}
