package proc

// inetlinger.go - SO_LINGER (BUG-0088): struct linger { int l_onoff; int
// l_linger; }, eight bytes where the other socket options are four. On a
// TCP socket it goes to gVisor, whose Close resets the connection (an RST,
// ECONNRESET at the peer) when linger is on with a zero timeout, as Linux
// does; Node's socket.resetAndDestroy() is that. A Unix socket accepts it
// and closes as always (it has nothing to linger over). Never blocks a
// close for the timeout: gVisor sends what is queued in the background.
// Docs: docs/02-architecture/POSIX_COVERAGE.md (54, 55).

import (
	"encoding/binary"
	"syscall"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
)

const lingerBytes = 8

// setLinger is setsockopt(SO_LINGER) on s from the user's struct at va.
func (p *Process) setLinger(s sockOptioner, va, n uint64) int64 {
	if n < lingerBytes {
		return -int64(syscall.EINVAL)
	}
	var b [lingerBytes]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return errno(err)
	}
	if e, isUnix := s.(*sockEnd); isUnix { // W45-S04: kept for getsockopt, as Linux keeps it
		e.mu.Lock()
		e.linger = b
		e.mu.Unlock()
	}
	if in, isInet := s.(*inetSock); isInet {
		secs := int32(binary.LittleEndian.Uint32(b[4:]))
		in.ep.SocketOptions().SetLinger(tcpip.LingerOption{
			Enabled: binary.LittleEndian.Uint32(b[0:]) != 0,
			Timeout: time.Duration(max(secs, 0)) * time.Second,
		})
	}
	return 0
}

// lingerOption is getsockopt(SO_LINGER) of an inet socket.
func (s *inetSock) lingerOption() []byte {
	l := s.ep.SocketOptions().GetLinger()
	var b [lingerBytes]byte
	if l.Enabled {
		binary.LittleEndian.PutUint32(b[0:], 1)
	}
	binary.LittleEndian.PutUint32(b[4:], uint32(l.Timeout/time.Second))
	return b[:]
}
