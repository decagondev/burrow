package proc

// ptracemem.go - another process's memory (W35-S02): PTRACE_POKE*'s write
// (any mapped page, read-only text too, as Linux's FOLL_FORCE), the
// /proc/<pid>/mem file and process_vm_readv/writev. Everything goes
// through Mem's copy-in and copy-out (the physmap), never the target's
// CR3, and a write to a page shared with another process (a fork's
// copy-on-write page, the page cache's frame of a program's text) makes it
// the target's own first, so a breakpoint written into one program never
// shows in another running the same file (PIT-144). Must never: let a
// caller that may not trace the target read or write it.
// Docs: WAVE-35-debugging.md (S02), POSIX_COVERAGE.md (Debugging).

import (
	"io"
	"io/fs"
	"strconv"
	"sync"
	"syscall"
)

const iovMax = 1024 // IOV_MAX

// poke writes src into any mapped page of m, whatever its protection,
// copying a shared page first (PTRACE_POKE*, /proc/<pid>/mem).
func (m *Mem) poke(va uint64, src []byte) error { return m.load(va, src) }

// memRun copies between m at va and b page by page, stopping at the first
// page that fails: the bytes done, and the error if none were.
func (m *Mem) memRun(va uint64, b []byte, write bool) (int, error) {
	done := 0
	for done < len(b) {
		k := min(len(b)-done, int(PageSize-(va+uint64(done))%PageSize))
		var err error
		if write {
			err = m.poke(va+uint64(done), b[done:done+k])
		} else {
			err = m.CopyIn(va+uint64(done), b[done:done+k])
		}
		if err != nil {
			if done == 0 {
				return 0, err
			}
			break
		}
		done += k
	}
	return done, nil
}

// openMem opens /proc/<pid>/mem or /proc/<pid>/task/<tid>/mem (BUG-0123:
// gdb opens a thread's; false for any other name): the target's memory at
// the time of the open, for a caller that may trace it. A tid must be one of
// the process's threads, and every thread's memory is the process's.
func (p *Process) openMem(name string, flags int) (int64, bool) {
	parts := p.procParts(name) // BUG-0229: wherever its /proc is mounted
	task := len(parts) == 5 && parts[2] == "task"
	if (len(parts) != 3 && !task) || parts[0] != "proc" || parts[len(parts)-1] != "mem" || p.kindOf(name) != "proc" {
		return 0, false
	}
	pid, err := strconv.Atoi(parts[1])
	s := p.sys
	s.mu.Lock()
	q := s.byPID[p.procPID(name, pid)] // W39-S03: as the mount numbers it
	s.mu.Unlock()
	if err == nil && q != nil && task {
		tid, terr := strconv.Atoi(parts[3])
		q.mu.Lock()
		_, mine := q.threads[p.procPID(name, tid)]
		q.mu.Unlock() // before q may become nil (it was unlocked after, a nil dereference)
		if terr != nil || !mine {
			q = nil
		}
	}
	switch {
	case err != nil || q == nil || q.TID() == 0:
		return -int64(syscall.ENOENT), true
	case !s.mayPtrace(p, q):
		return -int64(syscall.EACCES), true
	}
	q.mu.Lock()
	mem := q.mem
	q.mu.Unlock()
	d := newFile(&memFile{mem: mem}, nil)
	d.setPath(name)
	d.flags = flags &^ (oCreat | oExcl | oTrunc | oCloexec)
	n, err := p.fds.add(d, 0, flags&oCloexec != 0)
	if err != nil {
		d.unref()
		return errno(err), true
	}
	return int64(n), true
}

// memFile is an open /proc/<pid>/mem: offsets are addresses; a read or
// write of an address with nothing mapped is EIO, as on Linux.
type memFile struct {
	mem *Mem
	mu  sync.Mutex
	off int64
}

func (f *memFile) ReadAt(b []byte, off int64) (int, error) {
	n, err := f.mem.memRun(uint64(off), b, false)
	if err != nil {
		return 0, syscall.EIO
	}
	return n, nil
}

func (f *memFile) WriteAt(b []byte, off int64) (int, error) {
	n, err := f.mem.memRun(uint64(off), b, true)
	if err != nil {
		return 0, syscall.EIO
	}
	return n, nil
}

func (f *memFile) Read(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.ReadAt(b, f.off)
	f.off += int64(n)
	return n, err
}

func (f *memFile) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.WriteAt(b, f.off)
	f.off += int64(n)
	return n, err
}

func (f *memFile) Seek(off int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		off += f.off
	default:
		return 0, syscall.EINVAL
	}
	if off < 0 {
		return 0, syscall.EINVAL
	}
	f.off = off
	return off, nil
}

func (f *memFile) Close() error               { return nil }
func (f *memFile) Stat() (fs.FileInfo, error) { return anonInfo("mem"), nil }

// process_vm_readv(pid, local, liovcnt, remote, riovcnt, flags) and
// process_vm_writev: the bytes copied until the first page that fails
// (EFAULT if none). pid is in the caller's pid namespace (BUG-0234).
func processVM(write bool) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		if a[5] != 0 || a[2] > iovMax || a[4] > iovMax {
			return ok(-int64(syscall.EINVAL))
		}
		var q *Thread
		if g := p.in(int(int32(a[0]))); g > 0 { // BUG-0234: the caller's number (PIT-161)
			q = p.sys.threadOf(g)
		}
		switch {
		case q == nil:
			return ok(-int64(syscall.ESRCH))
		case !p.sys.mayPtrace(p, q.p):
			return ok(-int64(syscall.EPERM))
		}
		local, e1 := p.iovecs(a[1], a[2]) // sockmsg.go's, cut to maxIO
		remote, e2 := p.iovecs(a[3], a[4])
		if e1 != 0 || e2 != 0 {
			return ok(min(e1, e2))
		}
		q.p.mu.Lock()
		them := q.p.mem
		q.p.mu.Unlock()
		return ok(copyVM(p.mem, them, local, remote, write))
	}
}

// copyVM moves bytes between the local and remote iovecs in order, a page
// at most at a time, until either side ends or fails.
func copyVM(me, them *Mem, local, remote [][2]uint64, write bool) int64 {
	var total int64
	li, lo, ri, ro := 0, uint64(0), 0, uint64(0)
	buf := make([]byte, PageSize)
	for li < len(local) && ri < len(remote) {
		if lo == local[li][1] {
			li, lo = li+1, 0
			continue
		}
		if ro == remote[ri][1] {
			ri, ro = ri+1, 0
			continue
		}
		k := min(local[li][1]-lo, remote[ri][1]-ro, PageSize-(remote[ri][0]+ro)%PageSize)
		b := buf[:k]
		lva, rva := local[li][0]+lo, remote[ri][0]+ro
		var err error
		if write { // no FOLL_FORCE here: the target's protections hold
			if err = me.CopyIn(lva, b); err == nil {
				err = them.CopyOut(rva, b)
			}
		} else if err = them.CopyIn(rva, b); err == nil {
			err = me.CopyOut(lva, b)
		}
		if err != nil {
			break
		}
		total += int64(k)
		lo, ro = lo+k, ro+k
	}
	if total == 0 && (li < len(local) && ri < len(remote)) {
		return -int64(syscall.EFAULT)
	}
	return total
}

func init() {
	table[310] = processVM(false)
	table[311] = processVM(true)
}
