package proc

// flock.go - flock(2) (W29-S01: CPython's census; fcntl.flock). Like the
// record locks of fcntl (fdcalls.go, W19-S06), whole-file locks are not
// kept: a valid request on an open descriptor is granted at once, so two
// processes may both hold LOCK_EX (named in POSIX_COVERAGE.md). It never
// changes a file. The extended-attribute calls it once refused with
// EOPNOTSUPP are xattr.go's since W41-S02.
// Docs: POSIX_COVERAGE.md (Files), WAVE-29-python.md.

import "syscall"

const (
	lockSH = 1 // flock's operations
	lockEX = 2
	lockNB = 4
	lockUN = 8
)

// flock(fd, operation).
func sysFlockFn(p *Process, a [6]uint64) (int64, bool) {
	if p.fds.get(a[0]) == nil {
		return ok(-int64(syscall.EBADF))
	}
	switch a[1] &^ lockNB {
	case lockSH, lockEX, lockUN:
		return ok(0)
	}
	return ok(-int64(syscall.EINVAL))
}

func init() {
	table[73] = sysFlockFn
}
