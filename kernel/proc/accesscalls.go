package proc

// accesscalls.go - access, faccessat and faccessat2: whether the process
// could use a file. Never opens it. Docs: docs/man/man2/access.2,
// POSIX_COVERAGE.md.

import (
	"io/fs"
	"syscall"

	"burrow/kernel/vfs"
)

// access/faccessat(path, mode): F_OK (0) asks only whether it exists;
// R_OK, W_OK and X_OK are checked with the real ids (W19-S04), as a
// set-user-id program asks what its caller may do.
func sysAccessFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.accessAt(uint64(atFDCWD&0xFFFFFFFF), a[0], uint32(a[1]), false, true))
}

func sysFaccessatFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.accessAt(a[0], a[1], uint32(a[2]), false, true))
}

// faccessat2(dirfd, path, mode, flags): AT_EACCESS checks with the
// effective ids instead; AT_SYMLINK_NOFOLLOW asks about a final link itself
// (BUG-0100: glib's g_file_query_exists, which Burrow refused), whose own
// permissions are rwx for everyone.
func sysFaccessat2Fn(p *Process, a [6]uint64) (int64, bool) {
	if a[3]&^(atEaccess|atSymlinkNofollw) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.accessAt(a[0], a[1], uint32(a[2]), a[3]&atEaccess != 0, a[3]&atSymlinkNofollw == 0))
}

const atEaccess = 0x200

func (p *Process) accessAt(dirfd, nameVA uint64, mode uint32, effective, follow bool) int64 {
	if mode&^7 != 0 { // BUG-0322
		return -int64(syscall.EINVAL)
	}
	s, err := p.mem.CString(nameVA, 4096)
	if err != nil {
		return errno(err)
	}
	start, raw, err := p.rawStart(dirfd, s)
	if err != nil {
		return errno(err)
	}
	c := p.Cred()
	if !effective {
		c.UID[idFS], c.GID[idFS] = c.UID[idReal], c.GID[idReal]
		c.accessCaps() // W38-S01: as Linux's access(2), root's capabilities only for a real root
	}
	name, err := p.lookupFrom(&c, start, raw, follow, p.caller()) // the walk is searched with the same ids
	if err != nil {
		return errno(err)
	}
	if !follow {
		info, err := p.statPath(name, false)
		if err != nil || mode&7 == 0 || isLink(info) {
			return errno(err)
		}
	}
	info, err := p.statPath(name, true)
	if err != nil || mode == 0 {
		return errno(err)
	}
	if !c.allows(info, mode) {
		return -int64(syscall.EACCES)
	}
	if mode&mayWrite != 0 && p.mountFlags(name)&vfs.ReadOnly != 0 && info.Mode()&(fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket) == 0 {
		return -int64(syscall.EROFS) // BUG-0322: test -w said a read-only mount could be written
	}
	return 0
}
