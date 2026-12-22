package proc

// memfdopen.go - a memfd opened again by its name in /proc/<pid>/fd
// (BUG-0266): a description of its own, with its own position and the
// access asked for, so one opened O_RDONLY cannot write the object, map it
// writable or seal it. Mozilla hands its child processes such copies.
// Never gives back the description it was opened from. Docs:
// POSIX_COVERAGE.md.

import "syscall"

// reopenMemfd is a new description of o, or an error to answer.
func reopenMemfd(o *shmObj, flags int) (*file, int64) {
	if flags&oTrunc != 0 && flags&oAccMode != oRDONLY {
		if o.resizeSealed(0) {
			return nil, -int64(syscall.EPERM)
		}
		o.truncate(0)
		o.zapPastEnd() // BUG-0159
	}
	f := newFile(openShm(o), nil)
	f.flags = flags & (oAccMode | oNonblock | oAppend)
	return f, 0
}

// mmapShm is mmap(MAP_SHARED) of a shared object's descriptor f: EACCES
// for one not open for reading, or for writing without O_RDWR; mprotect
// cannot make a read-only descriptor's mapping writable later either.
func (p *Process) mmapShm(f *file, o *shmObj, off, n uint64, pr Prot, none, fixed bool, addr uint64) int64 {
	f.mu.Lock()
	acc := f.flags & oAccMode
	f.mu.Unlock()
	if acc == oWRONLY || acc == oRDONLY && pr&ProtWrite != 0 {
		return -int64(syscall.EACCES)
	}
	return p.mmapObject(o, off, n, pr, none, fixed, acc == oRDONLY, addr)
}
