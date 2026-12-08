package proc

// writefull.go - a write(2) or writev(2) of more than one kernel write
// (maxIO) goes on in pieces of maxIO, as Linux's write moves the whole
// count to a regular file, a pipe or a stream socket unless it would block
// (O_NONBLOCK), is interrupted, or fails: what was written then stands, a
// short count. OpenJDK's SocketChannel/ShortWrite sends 3 MB in one
// blocking writev and calls a shorter count a bug (W45-S04, the write side
// of BUG-0154). Datagram, seqpacket and netlink sockets, terminals and
// devices keep one write per call: a message must never be cut in two.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S04).

import "encoding/binary"

// writesWhole says whether f's writes carry on past maxIO.
func writesWhole(f *file) bool {
	switch d := device(f).(type) {
	case *inetSock:
		return d.typ == sockStream
	case *sockEnd:
		return d.typ == sockStream
	case nowWriter: // a pipe or a FIFO
		return true
	}
	return regularData(f)
}

// writeAll writes n bytes that piece(off, k) copies in, maxIO at a time
// while each piece is written whole; the first piece is always written
// (its errors are the call's).
func (t *Thread) writeAll(fd, n uint64, piece func(off, k uint64) ([]byte, error)) int64 {
	var done uint64
	for {
		b, err := piece(done, min(n-done, maxIO))
		if err != nil {
			if done > 0 {
				return int64(done)
			}
			return errno(err)
		}
		r := t.write(fd, b)
		if r < 0 {
			if done > 0 {
				return int64(done) // what was written stands
			}
			return r
		}
		done += uint64(r)
		if uint64(r) < uint64(len(b)) || done >= n || !writesWhole(t.p.fds.get(fd)) {
			return int64(done)
		}
	}
}

// iovPiece copies in bytes [off, off+k) of the iovecs in iov (16 bytes each).
func (p *Process) iovPiece(iov []byte, off, k uint64) ([]byte, error) {
	out := make([]byte, 0, k)
	var at uint64 // where this vector starts in the whole
	for i := 0; i+16 <= len(iov) && uint64(len(out)) < k; i += 16 {
		base, n := binary.LittleEndian.Uint64(iov[i:]), binary.LittleEndian.Uint64(iov[i+8:])
		if at+n > off+uint64(len(out)) {
			from := off + uint64(len(out)) - at
			take := min(n-from, k-uint64(len(out)))
			b := make([]byte, take)
			if err := p.mem.CopyIn(base+from, b); err != nil {
				return nil, err
			}
			out = append(out, b...)
		}
		at += n
	}
	return out, nil
}
