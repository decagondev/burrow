package proc

// shmalloc.go - fallocate on a shared memory object (W45-S02): memfd and
// /dev/shm, Linux's tmpfs. ZGC commits its heap by fallocate on a memfd it
// maps at several addresses and gives memory back by punching holes, and
// takes an error from fallocate for running out of memory, so a commit must
// take its frames at once: a page fault later must never find none. Mode 0
// and FALLOC_FL_KEEP_SIZE allocate every page of the range (ENOSPC when
// none is left, as tmpfs says), mode 0 also grows the size;
// FALLOC_FL_PUNCH_HOLE with KEEP_SIZE makes the range read as zeros through
// every descriptor and mapping, as Linux's does. Burrow keeps no list of
// the pages mapping an object, so a punched page's frame stays with the
// object until the object is freed: the bytes are Linux's, the memory is
// not given back early (POSIX_COVERAGE.md). Must never free a frame a page
// table may still name.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S02).

import "syscall"

const (
	fallocKeepSize  = 1
	fallocPunchHole = 2
)

// fallocateShm answers fallocate(2) for a shared object's descriptor.
func fallocateShm(o *shmObj, mode uint64, off, n int64) int64 {
	switch {
	case mode == 0 && o.resizeSealed(off+n), mode&fallocPunchHole != 0 && o.sealedAgainstWrites(): // BUG-0230
		return -int64(syscall.EPERM)
	}
	switch mode {
	case 0, fallocKeepSize:
		if err := o.commit(off, n, mode == 0); err != nil {
			return -int64(syscall.ENOSPC)
		}
		return 0
	case fallocPunchHole | fallocKeepSize:
		o.punch(off, n)
		return 0
	}
	return -int64(syscall.EOPNOTSUPP)
}

// commit gives every page of [off, off+n) its frame, and the object at
// least that size unless keep.
func (o *shmObj) commit(off, n int64, grow bool) error {
	for i := off / PageSize; i <= (off+n-1)/PageSize; i++ {
		if _, err := o.frame(i); err != nil {
			return err
		}
	}
	if grow {
		o.mu.Lock()
		o.size = max(o.size, off+n)
		o.mu.Unlock()
	}
	return nil
}

// punch zeroes [off, off+n) in the frames the object has; pages without one
// read as zeros already.
func (o *shmObj) punch(off, n int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i := off / PageSize; i <= (off+n-1)/PageSize; i++ {
		pa, ok := o.frames[i]
		if !ok {
			continue
		}
		lo := max(off-i*PageSize, 0)
		hi := min(off+n-i*PageSize, PageSize)
		clear(o.nu.Frame(pa)[lo:hi])
	}
}
