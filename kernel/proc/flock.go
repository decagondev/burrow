package proc

// flock.go - flock(2) and the extended-attribute calls (W29-S01: CPython's
// census; fcntl.flock, and shutil's copystat asking for xattrs). Like the
// record locks of fcntl (fdcalls.go, W19-S06), whole-file locks are not
// kept: a valid request on an open descriptor is granted at once, so two
// processes may both hold LOCK_EX (named in POSIX_COVERAGE.md). No file
// system Burrow mounts has extended attributes, so every xattr call says
// EOPNOTSUPP, as Linux does on such a file system, and callers that check
// for it (shutil, tar) go on. It never changes a file.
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

// The xattr calls on a descriptor: EBADF for a bad one, else EOPNOTSUPP.
func sysFxattrFn(p *Process, a [6]uint64) (int64, bool) {
	if p.fds.get(a[0]) == nil {
		return ok(-int64(syscall.EBADF))
	}
	return ok(-int64(syscall.EOPNOTSUPP))
}

// The xattr calls on a path: EOPNOTSUPP.
func sysXattrFn(*Process, [6]uint64) (int64, bool) { return ok(-int64(syscall.EOPNOTSUPP)) }

func init() {
	table[73] = sysFlockFn
	// setxattr, lsetxattr, getxattr, lgetxattr, listxattr, llistxattr, removexattr, lremovexattr
	for _, nr := range []uint64{188, 189, 191, 192, 194, 195, 197, 198} {
		table[nr] = sysXattrFn
	}
	for _, nr := range []uint64{190, 193, 196, 199} { // fsetxattr, fgetxattr, flistxattr, fremovexattr
		table[nr] = sysFxattrFn
	}
}
