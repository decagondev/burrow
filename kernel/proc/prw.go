package proc

// prw.go - pread64 and pwrite64 (W18-S03; memfd users want them): read or
// write at an offset without moving the description's own, for any file
// whose file system can (io.ReaderAt, io.WriterAt: tarfs, memfs, FAT,
// /tmp and FAT writes, shared objects; since W42-S06 disk nodes). Pipes,
// sockets and terminals are ESPIPE, as Linux says. Docs: POSIX_COVERAGE.md.

import (
	"io"
	"io/fs"
	"syscall"
)

// readerAt is what pread reads f with: its file or its device (W42-S06: a
// disk node), or a device without positions (/dev/zero, BUG-0322).
func readerAt(f *file) (io.ReaderAt, int64) {
	if r, ok := f.f.(io.ReaderAt); ok {
		return r, 0
	}
	if _, isDir := f.f.(fs.ReadDirFile); isDir {
		return nil, -int64(syscall.EISDIR)
	}
	d := device(f)
	if r, ok := d.(io.ReaderAt); ok {
		return r, 0
	}
	if _, seeks := d.(io.Seeker); seeks {
		return anyPlace{f}, 0
	}
	return nil, -int64(syscall.ESPIPE)
}

// writerAt is readerAt for pwrite.
func writerAt(f *file) (io.WriterAt, int64) {
	if w, ok := f.f.(io.WriterAt); ok {
		return w, 0
	}
	if _, seeks := device(f).(io.Seeker); seeks {
		return anyPlace{f}, 0
	}
	return nil, -int64(syscall.ESPIPE)
}

// anyPlace is a device every position of which is the same: /dev/null and
// /dev/zero, whose Seek does nothing.
type anyPlace struct{ f *file }

func (d anyPlace) ReadAt(b []byte, _ int64) (int, error) { return d.f.f.Read(b) }

func (d anyPlace) WriteAt(b []byte, _ int64) (int, error) {
	w, ok := device(d.f).(io.Writer)
	if !ok {
		return 0, syscall.EBADF
	}
	return w.Write(b)
}

// pread64(fd, buf, count, offset).
func sysPreadFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	switch {
	case f == nil || f.f == nil || f.flags&oAccMode == oWRONLY:
		return ok(-int64(syscall.EBADF))
	case int64(a[3]) < 0:
		return ok(-int64(syscall.EINVAL))
	}
	r, e := readerAt(f)
	if e < 0 {
		return ok(e)
	}
	return ok(p.preadAll(p.sharedAt(f, r), a[1], a[2], int64(a[3]))) // BUG-0154: past maxIO in pieces (readfull.go)
}

// pwrite64(fd, buf, count, offset).
func sysPwriteFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	switch {
	case f == nil || f.f == nil || f.flags&oAccMode == oRDONLY:
		return ok(-int64(syscall.EBADF))
	case int64(a[3]) < 0:
		return ok(-int64(syscall.EINVAL))
	}
	w, e := writerAt(f)
	if e < 0 {
		return ok(e)
	}
	b := make([]byte, min(a[2], maxIO))
	if err := p.mem.CopyIn(a[1], b); err != nil {
		return ok(errno(err))
	}
	b, e = p.fsizeLimited(f, b, int64(a[3])) // RLIMIT_FSIZE (fsize.go)
	if e < 0 {
		return ok(e)
	}
	n, err := w.WriteAt(b, int64(a[3]))
	if err != nil {
		return ok(errno(err))
	}
	f.modified(n)
	return ok(int64(n))
}

func init() {
	table[17] = sysPreadFn
	table[18] = sysPwriteFn
}

// iovTotal is the iovecs at va and their total length (EINVAL past maxIO).
func (p *Process) iovTotal(va, n uint64) ([][2]uint64, uint64, int64) {
	if n > 1024 {
		return nil, 0, -int64(syscall.EINVAL)
	}
	iov, e := p.iovecs(va, n)
	if e < 0 {
		return nil, 0, e
	}
	var total uint64
	for _, v := range iov {
		if total += v[1]; total > maxIO {
			return nil, 0, -int64(syscall.EINVAL)
		}
	}
	return iov, total, 0
}

// preadv(fd, iov, iovcnt, offset) (W29-S03): pread scattered over iovecs.
func sysPreadvFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	switch {
	case f == nil || f.f == nil || f.flags&oAccMode == oWRONLY:
		return ok(-int64(syscall.EBADF))
	case int64(a[3]) < 0:
		return ok(-int64(syscall.EINVAL))
	}
	r, e := readerAt(f)
	if e < 0 {
		return ok(e)
	}
	iov, total, e := p.iovTotal(a[1], a[2])
	if e < 0 {
		return ok(e)
	}
	b := make([]byte, total)
	n, err := p.sharedAt(f, r).ReadAt(b, int64(a[3])) // what a writer has not written back too (BUG-0322)
	if err != nil && err != io.EOF {
		return ok(errno(err))
	}
	b = b[:n]
	for _, v := range iov {
		k := min(v[1], uint64(len(b)))
		if err := p.mem.CopyOut(v[0], b[:k]); err != nil {
			return ok(errno(err))
		}
		b = b[k:]
	}
	return ok(int64(n))
}

// pwritev(fd, iov, iovcnt, offset) (W29-S03): pwrite gathered from iovecs.
func sysPwritevFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	switch {
	case f == nil || f.f == nil || f.flags&oAccMode == oRDONLY:
		return ok(-int64(syscall.EBADF))
	case int64(a[3]) < 0:
		return ok(-int64(syscall.EINVAL))
	}
	w, e := writerAt(f)
	if e < 0 {
		return ok(e)
	}
	iov, total, e := p.iovTotal(a[1], a[2])
	if e < 0 {
		return ok(e)
	}
	b := make([]byte, 0, total)
	for _, v := range iov {
		part := make([]byte, v[1])
		if err := p.mem.CopyIn(v[0], part); err != nil {
			return ok(errno(err))
		}
		b = append(b, part...)
	}
	b, e = p.fsizeLimited(f, b, int64(a[3])) // RLIMIT_FSIZE (fsize.go)
	if e < 0 {
		return ok(e)
	}
	n, err := w.WriteAt(b, int64(a[3]))
	if err != nil && n == 0 {
		return ok(errno(err))
	}
	f.modified(n)
	return ok(int64(n))
}

// fallocate(fd, mode, offset, len) (W29-S03; posix_fallocate): mode 0
// makes a regular file at least offset+len long, FALLOC_FL_KEEP_SIZE (1)
// has nothing to reserve; punching or collapsing is EOPNOTSUPP. A pipe is
// ESPIPE, another file that is not regular ENODEV, as Linux says. A memfd
// or /dev/shm object commits its frames and punches holes (W45-S02,
// shmalloc.go).
func sysFallocateFn(p *Process, a [6]uint64) (int64, bool) {
	const keepSize = 1
	f := p.fds.get(a[0])
	off, n := int64(a[2]), int64(a[3])
	switch {
	case f == nil || f.f == nil || f.flags&oAccMode == oRDONLY:
		return ok(-int64(syscall.EBADF))
	case off < 0 || n <= 0:
		return ok(-int64(syscall.EINVAL))
	}
	if s, isShm := f.f.(*shmFile); isShm { // W45-S02: tmpfs's modes (shmalloc.go)
		return ok(fallocateShm(s.o, a[1], off, n))
	}
	if a[1]&^keepSize != 0 {
		return ok(-int64(syscall.EOPNOTSUPP))
	}
	switch w := f.f.(type) {
	case *wfile:
		w.c.mu.Lock()
		short := w.c.sizeLocked() < off+n // not len(data): a file in place has none (BUG-0321)
		whole := w.c.blk == nil && w.c.sh == nil
		w.c.mu.Unlock()
		if off+n < off || whole && !fits(off+n) {
			return ok(-int64(syscall.EFBIG))
		}
		if a[1] == 0 && short {
			if _, e := p.fsizeLimited(f, []byte{0}, off+n-1); e < 0 {
				return ok(e)
			}
			return ok(p.sys.onOK(errno(w.Truncate(off+n)), func() { f.modified(1) }))
		}
		return ok(0)
	case interface{ pipeOf() *pipe }:
		return ok(-int64(syscall.ESPIPE))
	}
	return ok(-int64(syscall.ENODEV))
}

// sched_get_priority_max and _min (W29-S03): SCHED_FIFO (1) and SCHED_RR
// (2) span 1..99, SCHED_OTHER (0), BATCH (3) and IDLE (5) only 0.
func schedPriorityRange(policy uint64, max bool) int64 {
	switch policy {
	case 1, 2:
		if max {
			return 99
		}
		return 1
	case 0, 3, 5:
		return 0
	}
	return -int64(syscall.EINVAL)
}

func sysSchedGetPriorityMaxFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(schedPriorityRange(a[0], true))
}

func sysSchedGetPriorityMinFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(schedPriorityRange(a[0], false))
}

func init() {
	table[295] = sysPreadvFn
	table[296] = sysPwritevFn
	table[285] = sysFallocateFn
	table[146] = sysSchedGetPriorityMaxFn
	table[147] = sysSchedGetPriorityMinFn
}
