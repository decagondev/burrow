package proc

// metacalls.go - names and metadata (W13-S05): rename, renameat and
// renameat2 (RENAME_NOREPLACE), handed to the VFS (inside one mount, as
// Linux); fsync and fdatasync, which write back what a big file open for
// writing keeps (wfile.Sync, W24-S03; otherwise a write is on the disk when
// write returns, and FAT flushes each change). utimensat is utimes.go
// (W29-S02). Permissions are checked as perm.go says (W19-S04); the owner
// calls are ownercalls.go. Docs: POSIX_COVERAGE.md.

import (
	"io/fs"
	"syscall"
)

const renameNoreplace = 1

type renamer interface {
	Rename(oldname, newname string) error
}

func (p *Process) renameAt(olddirfd, oldVA, newdirfd, newVA, flags uint64) int64 {
	if flags&^renameNoreplace != 0 {
		return -int64(syscall.EINVAL)
	}
	if p.rmdirDot(oldVA) != 0 || p.rmdirDot(newVA) != 0 { // the last part is "." or ".." (BUG-0322)
		return -int64(syscall.EBUSY)
	}
	from, err := p.atNoFollow(olddirfd, oldVA) // a link is renamed, not its target
	if err != nil {
		return errno(err)
	}
	to, err := p.atNoFollow(newdirfd, newVA)
	if err != nil {
		return errno(err)
	}
	if !p.sameMount(from, to) {
		return -int64(syscall.EXDEV) // before the names' own checks, as Linux (BUG-0090)
	}
	c := p.Cred()
	src, err := p.statPath(from, false)
	if err != nil {
		return errno(err)
	}
	dst, err := p.statPath(to, false)
	if err == nil && flags&renameNoreplace != 0 {
		return -int64(syscall.EEXIST)
	}
	if err := p.mayRemove(&c, from, src); err != nil { // W19-S04: both directories, the sticky rule on both names
		return errno(err)
	}
	if err := p.llReparent(&c, from, to); err != nil { // W38-S03: REFER
		return errno(err)
	}
	if err := p.mayMake(&c, to, src.Mode()); err != nil {
		return errno(err)
	}
	if dst != nil {
		if err := p.mayRemove(&c, to, dst); err != nil {
			return errno(err)
		}
	}
	r, ok := p.files().(renamer)
	if !ok {
		return -int64(syscall.EROFS)
	}
	return p.sys.onOK(errno(p.sys.written.change(from, to, func() error { return r.Rename(from, to) })), // BUG-0047
		func() {
			p.sys.noteMoved(from, to, src.IsDir(), dst != nil)
			p.sys.movePaths(p.files(), from, to) // BUG-0202: what is open there follows
		})
}

const atFDCWDArg = uint64(atFDCWD & 0xFFFFFFFF)

// sameMount says whether a and b lie in one mount. Linux's rename and link
// answer EXDEV for two mounts before looking at the names or their
// permissions (BUG-0090: Node's test-fs-error-messages renames from /tmp
// onto a directory on the FAT test disk and wants EXDEV, not EACCES).
func (p *Process) sameMount(a, b string) bool {
	m, ok := p.files().(interface{ MountOf(string) string })
	return !ok || m.MountOf(a) == m.MountOf(b)
}

func sysRenameFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.renameAt(atFDCWDArg, a[0], atFDCWDArg, a[1], 0))
}

func sysRenameatFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.renameAt(a[0], a[1], a[2], a[3], 0))
}

func sysRenameat2Fn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.renameAt(a[0], a[1], a[2], a[3], a[4]))
}

// fsync, fdatasync: the descriptor must be open; a file that keeps writes
// back (wfile) writes them now, also when another descriptor wrote them,
// and then the file system it is on (W57-S06; before, every one) what it
// holds back: one commit of its journal, which callers waiting for the same
// one share.
func sysFsyncFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil {
		return ok(-int64(syscall.EBADF))
	}
	if s, isS := f.f.(interface{ Sync() error }); isS {
		if err := s.Sync(); err != nil {
			return ok(errno(err))
		}
	}
	at := f.getPath()
	one, can := p.files().(interface{ SyncAt(string) error })
	if at == "" || !can {
		return ok(errno(p.sys.syncFiles()))
	}
	if err := p.sys.written.flushName(at); err != nil {
		return ok(errno(err))
	}
	return ok(errno(one.SyncAt(at)))
}

// pathExists answers the metadata calls that take a path: 0 if it exists.
func (p *Process) pathExists(dirfd, nameVA uint64) int64 {
	name, err := p.at(dirfd, nameVA)
	if err != nil {
		return errno(err)
	}
	if _, err := fs.Stat(p.files(), name); err != nil {
		return errno(err)
	}
	return 0
}

func init() {
	for nr, h := range map[uint64]handler{
		82: sysRenameFn, 264: sysRenameatFn, 316: sysRenameat2Fn,
		74: sysFsyncFn, 75: sysFsyncFn, // fsync, fdatasync (chmod and chown: ownercalls.go)
	} {
		table[nr] = h
	}
}
