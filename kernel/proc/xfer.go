package proc

// xfer.go - sendfile(2) and copy_file_range(2) (W29-S03; CPython's
// os.sendfile, shutil's fast copy and asyncio's sock_sendfile): the bytes
// move inside the kernel, in pieces of at most maxIO, through the same
// paths read and write take, so a socket, a pipe or O_NONBLOCK behave as
// they do for write. The input must be a file that can be read at an
// offset (EINVAL otherwise, as Linux for a pipe or socket); with an offset
// pointer the descriptor's own position stays, without one it moves.
// copy_file_range writes at an offset too, so its output must be a
// regular file (EBADF if opened O_APPEND, as Linux). Never holds a lock
// across a write that may block. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io"
	"syscall"
)

// xferSource is the readable, offset-addressable input of fd.
func (p *Process) xferSource(fd uint64) (*file, io.ReaderAt, int64) {
	f := p.fds.get(fd)
	if f == nil || f.f == nil || f.flags&oAccMode == oWRONLY {
		return nil, nil, -int64(syscall.EBADF)
	}
	r, isR := f.f.(io.ReaderAt)
	if !isR {
		return nil, nil, -int64(syscall.EINVAL)
	}
	return f, p.sharedAt(f, r), 0 // BUG-0322: what a writer has not written back too
}

// xferOffset is where a transfer starts: *offVA, or f's own position.
func (p *Process) xferOffset(f *file, offVA uint64) (int64, int64) {
	if offVA != 0 {
		var b [8]byte
		if err := p.mem.CopyIn(offVA, b[:]); err != nil {
			return 0, errno(err)
		}
		off := int64(binary.LittleEndian.Uint64(b[:]))
		if off < 0 {
			return 0, -int64(syscall.EINVAL)
		}
		return off, 0
	}
	s, isS := f.f.(io.Seeker)
	if !isS {
		return 0, -int64(syscall.ESPIPE)
	}
	off, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, errno(err)
	}
	return off, 0
}

// xferMoved records that n bytes went from off: in *offVA, or f's position.
func (p *Process) xferMoved(f *file, offVA uint64, off, n int64) int64 {
	if offVA != 0 {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(off+n))
		return errno(p.mem.CopyOut(offVA, b[:]))
	}
	if s, isS := f.f.(io.Seeker); isS {
		if _, err := s.Seek(off+n, io.SeekStart); err != nil {
			return errno(err)
		}
	}
	return 0
}

// sendfile(out_fd, in_fd, *offset, count).
func sysSendfileFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	in, r, e := p.xferSource(a[1])
	if e < 0 {
		return ok(e)
	}
	if out := p.fds.get(a[0]); out == nil || out.flags&oAccMode == oRDONLY {
		return ok(-int64(syscall.EBADF))
	} else if out.flags&oAppend != 0 {
		return ok(-int64(syscall.EINVAL)) // as Linux
	}
	off, e := p.xferOffset(in, a[2])
	if e < 0 {
		return ok(e)
	}
	var done int64
	for done < int64(a[3]) {
		buf := make([]byte, min(int64(a[3])-done, maxIO))
		k, err := r.ReadAt(buf, off+done)
		if err != nil && err != io.EOF {
			if done == 0 {
				return ok(errno(err))
			}
			break
		}
		if k == 0 {
			break
		}
		w := t.write(a[0], buf[:k]) // with its SIGPIPE (BUG-0322)
		if w < 0 {
			if done == 0 {
				return ok(w)
			}
			break
		}
		done += w
		if w < int64(k) {
			break
		}
	}
	return ok(firstErr(p.xferMoved(in, a[2], off, done), done))
}

// copy_file_range(fd_in, *off_in, fd_out, *off_out, len, flags).
func sysCopyFileRangeFn(p *Process, a [6]uint64) (int64, bool) {
	if a[5] != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	in, r, e := p.xferSource(a[0])
	if e < 0 {
		return ok(e)
	}
	out := p.fds.get(a[2])
	if out == nil || out.f == nil || out.flags&oAccMode == oRDONLY || out.flags&oAppend != 0 {
		return ok(-int64(syscall.EBADF))
	}
	w, isW := out.f.(io.WriterAt)
	if !isW {
		return ok(-int64(syscall.EINVAL))
	}
	inOff, e := p.xferOffset(in, a[1])
	if e < 0 {
		return ok(e)
	}
	outOff, e := p.xferOffset(out, a[3])
	if e < 0 {
		return ok(e)
	}
	count, e := p.xferWithin(in, out, inOff, outOff, int64(a[4]))
	if e < 0 {
		return ok(e)
	}
	var done int64
	for done < count {
		buf := make([]byte, min(count-done, maxIO))
		k, err := r.ReadAt(buf, inOff+done)
		if err != nil && err != io.EOF && done == 0 {
			return ok(errno(err))
		}
		if k == 0 {
			break
		}
		b, e := p.fsizeLimited(out, buf[:k], outOff+done) // RLIMIT_FSIZE (BUG-0307)
		if e < 0 {
			return ok(e)
		}
		n, err := w.WriteAt(b, outOff+done)
		done += int64(n)
		if err != nil {
			if done == 0 {
				return ok(errno(err))
			}
			break
		}
		if n < k { // cut at the limit: what was copied is the answer
			break
		}
	}
	out.modified(int(done))
	if e := p.xferMoved(in, a[1], inOff, done); e < 0 {
		return ok(e)
	}
	return ok(firstErr(p.xferMoved(out, a[3], outOff, done), done))
}

// xferWithin is count, or if in and out are one file as much of it as there
// is to read now, so a copy never reads what it wrote; EINVAL if the two
// ranges meet (BUG-0307, as Linux).
func (p *Process) xferWithin(in, out *file, inOff, outOff, count int64) (int64, int64) {
	a, e := p.flockKeyOf(in)
	if e < 0 {
		return 0, e
	}
	b, e := p.flockKeyOf(out)
	if e < 0 || a != b {
		return count, min(e, 0)
	}
	st, e := p.fileStat(in)
	if e < 0 {
		return 0, e
	}
	count = min(count, int64(binary.LittleEndian.Uint64(st[48:]))-inOff) // st_size
	if count > 0 && inOff < outOff+count && outOff < inOff+count {
		return 0, -int64(syscall.EINVAL)
	}
	return count, 0
}

// firstErr is e if it is an error, else n.
func firstErr(e, n int64) int64 {
	if e < 0 {
		return e
	}
	return n
}

func init() {
	ttable[40] = sysSendfileFn
	table[326] = sysCopyFileRangeFn
}
