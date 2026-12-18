package proc

// rwv2.go - preadv2, pwritev2 and readahead (W52-S02; Alpine's Firefox
// writes with pwritev2 and RWF_NOAPPEND, and calls readahead). preadv2
// and pwritev2 are preadv and pwritev with flags, where an offset of -1
// means the description's own position (readv and writev). Of the flags,
// RWF_HIPRI (polled I/O) asks for nothing here; RWF_DSYNC and RWF_SYNC
// write the file through as fsync does, after the write; RWF_NOAPPEND
// writes at the offset given (Burrow's pwrite always does, even on an
// O_APPEND description); RWF_APPEND writes at the file's end (with an
// offset of -1 the position is not moved, unlike Linux). RWF_NOWAIT,
// RWF_ATOMIC and RWF_DONTCACHE are EOPNOTSUPP, as on a Linux file system
// without them, and so are bits Linux does not know. readahead checks its
// descriptor and returns 0: there is no page cache to fill ahead (Burrow's
// file systems read through their own). Never reads or writes beyond what
// preadv, pwritev, readv and writev would.
// Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S02).

import (
	"io/fs"
	"syscall"
)

// pwritev2's and preadv2's flags (Linux's RWF_*).
const (
	rwfHipri     = 0x01
	rwfDsync     = 0x02
	rwfSync      = 0x04
	rwfNowait    = 0x08
	rwfAppend    = 0x10
	rwfNoappend  = 0x20
	rwfSupported = rwfHipri | rwfDsync | rwfSync | rwfAppend | rwfNoappend
)

// preadv2(fd, iov, iovcnt, pos_l, pos_h, flags); on x86-64 pos_l is the offset.
func sysPreadv2Fn(t *Thread, a [6]uint64) (int64, bool) {
	switch {
	case a[5]&^rwfSupported != 0:
		return ok(-int64(syscall.EOPNOTSUPP))
	case int64(a[3]) == -1: // the write-only flags (RWF_APPEND, RWF_NOAPPEND) change nothing on a read
		return sysReadvFn(t, a)
	}
	return sysPreadvFn(t.p, a)
}

// pwritev2(fd, iov, iovcnt, pos_l, pos_h, flags).
func sysPwritev2Fn(t *Thread, a [6]uint64) (int64, bool) {
	p, flags := t.p, a[5]
	switch {
	case flags&^rwfSupported != 0:
		return ok(-int64(syscall.EOPNOTSUPP))
	case flags&rwfAppend != 0 && flags&rwfNoappend != 0:
		return ok(-int64(syscall.EINVAL))
	}
	if flags&rwfAppend != 0 {
		size, e := p.fdSize(a[0])
		if e < 0 {
			return ok(e)
		}
		a[3] = uint64(size)
	}
	var n int64
	if int64(a[3]) == -1 {
		n, _ = sysWritevFn(t, a)
	} else {
		n, _ = sysPwritevFn(p, a)
	}
	if n > 0 && flags&(rwfDsync|rwfSync) != 0 {
		if e, _ := sysFsyncFn(p, [6]uint64{a[0]}); e < 0 {
			return ok(e)
		}
	}
	return ok(n)
}

// fdSize is the size of the file open at fd, or -errno.
func (p *Process) fdSize(fd uint64) (int64, int64) {
	f := p.fds.get(fd)
	if f == nil || f.f == nil {
		return 0, -int64(syscall.EBADF)
	}
	info, err := f.f.Stat()
	if err != nil {
		return 0, errno(err)
	}
	return info.Size(), 0
}

// readahead(fd, offset, count): EBADF unless fd is open for reading, EINVAL
// for what is not a regular file (a pipe, a socket), else 0.
func sysReadaheadFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil || f.f == nil || f.flags&oAccMode == oWRONLY || f.flags&oPath != 0 {
		return ok(-int64(syscall.EBADF))
	}
	info, err := f.f.Stat()
	if err != nil || info.Mode()&fs.ModeType != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(0)
}

func init() {
	ttable[327] = sysPreadv2Fn
	ttable[328] = sysPwritev2Fn
	table[187] = sysReadaheadFn
}
