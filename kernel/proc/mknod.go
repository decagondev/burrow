package proc

// mknod.go - mknod(2) and mknodat(2) (W29-S03): a regular file is made as
// open(O_CREAT|O_EXCL) makes it (the umask applies, EEXIST if the name is
// taken); a named pipe's node is made where the file system keeps them
// (memfs, ext2; EPERM elsewhere, as Linux), and fifo.go opens it; a socket
// node is EPERM, which Linux answers too where a caller may not make one;
// a device node is CAP_MKNOD's (W41-S03: an overlay's whiteouts, device
// nodes in container images), where the file system keeps them.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"io/fs"
	"syscall"

	"burrow/kernel/vfs"
)

const (
	sIFMT  = 0o170000
	sIFREG = 0o100000
)

// mknodAt makes name (relative to dirfd) with mode's type and permissions.
func (p *Process) mknodAt(dirfd, nameVA uint64, mode uint32, dev uint64) int64 {
	switch mode & sIFMT {
	case 0, sIFREG:
	case syscall.S_IFIFO:
		return p.mkfifoAt(dirfd, nameVA, mode)
	case syscall.S_IFCHR, syscall.S_IFBLK:
		return p.mkdevAt(dirfd, nameVA, mode, dev&0xFFFFFFFF)
	case syscall.S_IFSOCK:
		return -int64(syscall.EPERM)
	default:
		return -int64(syscall.EINVAL)
	}
	fd := p.openAt(dirfd, nameVA, oWRONLY|oCreat|oExcl, mode&0o7777)
	if fd < 0 {
		return fd
	}
	p.fds.close(uint64(fd))
	return 0
}

// mknod(path, mode, dev).
func sysMknodFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.mknodAt(uint64(atFDCWD&0xFFFFFFFF), a[0], uint32(a[1]), a[2]))
}

// mknodat(dirfd, path, mode, dev).
func sysMknodatFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.mknodAt(a[0], a[1], uint32(a[2]), a[3]))
}

func init() {
	table[133] = sysMknodFn
	table[259] = sysMknodatFn
}

// fifoMaker is a file system that can hold named pipes (vfs.VFS).
type fifoMaker interface {
	MakeFifoAs(name string, n vfs.NewFile) error
}

// mkfifoAt makes a named pipe's node (fifo.go opens it), with the umask
// and the permissions a new file needs.
func (p *Process) mkfifoAt(dirfd, nameVA uint64, mode uint32) int64 {
	name, err := p.atNoFollow(dirfd, nameVA)
	if err != nil {
		return errno(err)
	}
	if _, err := p.statPath(name, false); err == nil {
		return -int64(syscall.EEXIST)
	}
	m, isM := p.files().(fifoMaker)
	if !isM {
		return -int64(syscall.EPERM)
	}
	c := p.Cred()
	if err := p.mayMake(&c, name, fs.ModeNamedPipe); err != nil {
		return errno(err)
	}
	return p.sys.onOK(errno(m.MakeFifoAs(name, p.newAttrs(&c, name, unixToMode(mode&0o7777), false))), func() { p.sys.noteCreated(name, false) })
}

// devMaker is a file system that can hold device nodes (vfs.VFS).
type devMaker interface {
	MakeDeviceAs(name string, n vfs.NewFile, rdev uint64) error
}

// mkdevAt makes a device node numbered dev (W41-S03), for CAP_MKNOD; a
// character device 0/0 (an overlay's whiteout) for anyone, as Linux.
func (p *Process) mkdevAt(dirfd, nameVA uint64, mode uint32, dev uint64) int64 {
	c := p.Cred()
	if !c.capable(capMknod) && (mode&sIFMT != syscall.S_IFCHR || dev != 0) { // Linux 5.8+: anyone may make a whiteout
		return -int64(syscall.EPERM)
	}
	name, err := p.atNoFollow(dirfd, nameVA)
	if err != nil {
		return errno(err)
	}
	if _, err := p.statPath(name, false); err == nil {
		return -int64(syscall.EEXIST)
	}
	m, isM := p.files().(devMaker)
	if !isM {
		return -int64(syscall.EPERM)
	}
	typ := fs.ModeDevice
	if mode&sIFMT == syscall.S_IFCHR {
		typ |= fs.ModeCharDevice
	}
	if err := p.mayMake(&c, name, typ); err != nil {
		return errno(err)
	}
	n := p.newAttrs(&c, name, unixToMode(mode&0o7777), false)
	n.Mode |= typ
	return p.sys.onOK(errno(m.MakeDeviceAs(name, n, dev)), func() { p.sys.noteCreated(name, false) })
}
