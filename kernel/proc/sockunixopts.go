package proc

// sockunixopts.go - a Unix socket's SOL_SOCKET options (from sockfile.go):
// kept as Linux keeps them, though some of them do nothing on one computer.
// Its two timeouts are sockwait.go's. Never blocks. Docs:
// docs/man/man2/getsockopt.2.

import (
	"encoding/binary"
	"syscall"
)

// option is getsockopt(SOL_SOCKET, name) as an int, or ENOPROTOOPT.
func (e *sockEnd) option(level, name uint64) ([]byte, int64) {
	if level != solSocket {
		return nil, -int64(syscall.ENOPROTOOPT)
	}
	if isTimeoutOption(level, name) { // BUG-0306
		return timeoutOption(e, name), 0
	}
	unlock := e.lockAll()
	defer unlock()
	var v int32
	switch name {
	case soLinger: // W45-S04
		return append([]byte(nil), e.linger[:]...), 0
	case soType:
		v = int32(e.typ)
	case soDomain: // W29-S02: CPython's socket(fileno=fd) asks what a descriptor is
		v = afUnix
	case soProtocol:
		v = 0
	case soError:
		v, e.err = int32(e.err), 0
	case soSndbuf:
		v = int32(e.sndbuf)
	case soRcvbuf:
		v = int32(e.rcvbuf)
	case soPasscred:
		if e.passcred {
			v = 1
		}
	case soAcceptconn:
		if e.lis != nil {
			v = 1
		}
	case soPeercred:
		c := e.peerCred
		if c.pid == 0 { // no peer (unconnected, or listening): Linux's {0, -1, -1}, never root's ids (W45-S04)
			c.uid, c.gid = ^uint32(0), ^uint32(0)
		}
		return ucred(c), 0
	case soReuseaddr, soKeepalive, soBroadcast, soReuseport:
		if e.flags&sockFlag(name) != 0 {
			v = 1
		}
	default:
		return nil, -int64(syscall.ENOPROTOOPT)
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return b[:], 0
}

// ucred is struct ucred {pid, uid, gid}.
func ucred(c peerCred) []byte {
	b := make([]byte, 12)
	binary.LittleEndian.PutUint32(b, uint32(c.pid))
	binary.LittleEndian.PutUint32(b[4:], c.uid)
	binary.LittleEndian.PutUint32(b[8:], c.gid)
	return b
}

// setOption is setsockopt(SOL_SOCKET, name, v): the buffer sizes (kept as
// Linux keeps them: doubled, within its limits) and SO_PASSCRED.
func (e *sockEnd) setOption(level, name uint64, v uint32) int64 {
	if level != solSocket {
		return -int64(syscall.ENOPROTOOPT)
	}
	unlock := e.lockAll()
	defer unlock()
	size := max(2*int(min(v, sockBufMax)), sockBufMin)
	switch name {
	case soSndbuf:
		e.sndbuf = size
	case soRcvbuf:
		e.rcvbuf = size
	case soPasscred:
		e.passcred = v != 0
	case soReuseaddr, soKeepalive, soBroadcast, soReuseport: // W29-S03: socketserver sets SO_REUSEADDR on Unix sockets; W48-S05 .NET reads SO_REUSEPORT
		if v != 0 {
			e.flags |= sockFlag(name)
		} else {
			e.flags &^= sockFlag(name)
		}
	default:
		return -int64(syscall.ENOPROTOOPT)
	}
	if sp := e.pair(); sp != nil {
		sp.notify()
	}
	return 0
}

// sockFlag is the bit a Unix socket keeps for a generic SOL_SOCKET flag.
func sockFlag(name uint64) uint8 {
	switch name {
	case soReuseaddr:
		return 1
	case soKeepalive:
		return 2
	case soReuseport:
		return 8
	}
	return 4 // soBroadcast
}
