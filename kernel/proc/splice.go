package proc

// splice.go - splice(2) (W41-S10: podman's rootlessport, a Go program,
// forwards a rootless container's published port with io.Copy, which
// tries splice between the sockets first). Burrow moves no pages between
// pipes and files, so splice answers as Linux does for files that cannot
// be spliced: EINVAL once both descriptors are open the right way round.
// Go, glibc's and libuv's callers take EINVAL as "copy it yourself"; Go
// takes ENOSYS as a failed copy, which is why it cannot stay unserved.
// Never moves a byte: a partial move from a socket into a full pipe would
// lose data. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import "syscall"

const spliceFlags = 0xf // SPLICE_F_MOVE, NONBLOCK, MORE, GIFT

// splice(fd_in, *off_in, fd_out, *off_out, len, flags).
func sysSpliceFn(p *Process, a [6]uint64) (int64, bool) {
	in, out := p.fds.get(a[0]), p.fds.get(a[2])
	if in == nil || in.flags&oAccMode == oWRONLY || out == nil || out.flags&oAccMode == oRDONLY {
		return ok(-int64(syscall.EBADF))
	}
	if a[5]&^spliceFlags != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	if a[4] == 0 {
		return ok(0)
	}
	return ok(-int64(syscall.EINVAL))
}

func init() { table[275] = sysSpliceFn }
