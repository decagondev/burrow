package proc

// seals.go - file seals on a shared object (BUG-0230): fcntl F_ADD_SEALS
// and F_GET_SEALS on a memfd or /dev/shm descriptor, and what each seal
// refuses, as Linux's memfd and shmem do. glycin, GTK's image loader since
// Alpine 3.25, sends each image in a memfd it seals and refuses one it
// cannot. F_SEAL_SHRINK and F_SEAL_GROW refuse ftruncate, fallocate and
// writes that change the size (EPERM); F_SEAL_WRITE and F_SEAL_FUTURE_WRITE
// refuse write(2), a writable MAP_SHARED mmap (EPERM) and mprotect to write
// (EACCES); F_SEAL_SEAL refuses more seals. An object starts with
// F_SEAL_SEAL unless memfd_create had MFD_ALLOW_SEALING (or MFD_NOEXEC_SEAL,
// which adds F_SEAL_EXEC). F_SEAL_WRITE is EBUSY while a writable shared
// mapping remains (Linux also counts a read-only one of a descriptor open
// for writing; this does not). F_SEAL_EXEC is kept, not enforced: a memfd
// here has no exec bits to change. Never takes m.mu while holding o.mu.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0230), POSIX_COVERAGE.md.

import (
	"errors"
	"syscall"
)

const (
	fAddSeals       = 1033
	fGetSeals       = 1034
	sealSeal        = 1
	sealShrink      = 2
	sealGrow        = 4
	sealWrite       = 8
	sealFutureWrite = 0x10
	sealExec        = 0x20
	sealAll         = sealSeal | sealShrink | sealGrow | sealWrite | sealFutureWrite | sealExec
	sealsNoWrites   = sealWrite | sealFutureWrite
	mfdNoexecSeal   = 8
	mfdExec         = 0x10
)

// errSealed is mprotect to write over an object sealed against writes.
var errSealed = errors.New("proc: sealed against writes")

// memfdSeals is a new memfd's seals for memfd_create's flags.
func memfdSeals(flags uint64) uint32 {
	switch {
	case flags&mfdNoexecSeal != 0:
		return sealExec
	case flags&mfdAllowSealing != 0:
		return 0
	}
	return sealSeal
}

// fcntlSeals answers F_ADD_SEALS and F_GET_SEALS.
func fcntlSeals(f *file, cmd, seals uint64) int64 {
	sf, isShm := f.f.(*shmFile)
	if !isShm {
		return -int64(syscall.EINVAL)
	}
	o := sf.o
	if cmd == fGetSeals {
		o.mu.Lock()
		defer o.mu.Unlock()
		return int64(o.seals)
	}
	f.mu.Lock()
	writable := f.flags&oAccMode != oRDONLY
	f.mu.Unlock()
	o.mu.Lock()
	sealed := o.seals&sealSeal != 0
	o.mu.Unlock()
	switch {
	case !writable:
		return -int64(syscall.EPERM)
	case seals&^sealAll != 0:
		return -int64(syscall.EINVAL)
	case sealed:
		return -int64(syscall.EPERM)
	case seals&sealWrite != 0 && o.writablyMapped():
		return -int64(syscall.EBUSY)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.seals&sealSeal != 0 { // sealed meanwhile
		return -int64(syscall.EPERM)
	}
	o.seals |= uint32(seals)
	return 0
}

// writablyMapped tells whether an address space maps o shared and writable.
func (o *shmObj) writablyMapped() bool {
	o.mu.Lock()
	ms := make([]*Mem, 0, len(o.mappers))
	for m := range o.mappers {
		ms = append(ms, m)
	}
	o.mu.Unlock()
	for _, m := range ms {
		if m.mapsWritable(o) {
			return true
		}
	}
	return false
}

func (m *Mem) mapsWritable(o *shmObj) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.areas {
		if a.shm == o && a.prot&ProtWrite != 0 && !a.none {
			return true
		}
	}
	return false
}

// writeSealedLocked is a write of n bytes at off refused (o.mu held).
func (o *shmObj) writeSealedLocked(off, n int64) bool {
	return o.seals&sealsNoWrites != 0 || o.seals&sealGrow != 0 && off+n > o.size
}

// resizeSealed is a change of size to n refused.
func (o *shmObj) resizeSealed(n int64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return n < o.size && o.seals&sealShrink != 0 || n > o.size && o.seals&sealGrow != 0
}

// sealedAgainstWrites is o sealed against writes (o may be nil).
func (o *shmObj) sealedAgainstWrites() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.seals&sealsNoWrites != 0
}

// sealedWriteLocked is any area in [lo, hi) a shared object's sealed
// against writes, or mapped from a read-only descriptor (m.mu held; o.mu after it is the allowed order).
func (m *Mem) sealedWriteLocked(lo, hi uint64) bool {
	for _, p := range m.pagesIn(lo, hi) {
		if m.pages[p].readOnly {
			return true
		}
	}
	for _, a := range m.areas {
		if a.start < hi && lo < a.end && (a.readOnly || a.shm.sealedAgainstWrites()) {
			return true
		}
	}
	return false
}
