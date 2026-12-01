package proc

// xattr.go - the extended-attribute calls (W41-S02): getxattr, setxattr,
// listxattr and removexattr by path (a final link followed), their l forms
// (the link itself) and f forms (a descriptor), over the file system's
// fsattr.Xattrer (ext2, memfs; vfs/xattr.go). The checks are Linux's
// xattr_permission and, with no security module, cap_inode_setxattr:
// "user." needs read or write permission on the file and lives only on
// regular files and directories (a sticky directory's for its owner);
// "trusted." is CAP_SYS_ADMIN's and hidden from others; "security." is
// read by anyone and written with CAP_SYS_ADMIN ("security.capability"
// with CAP_SETFCAP); "system." (POSIX ACLs) is EOPNOTSUPP, as on a file
// system without ACLs; immutable and append-only files take no change.
// A name is 1-255 bytes (else ERANGE), a value at most 64 KiB (E2BIG);
// a buffer too small is ERANGE and size 0 asks for the size. listxattr on
// a file system without attributes is an empty list, as Linux's.
// A change is an inotify IN_ATTRIB. Docs: WAVE-41-oci-podman.md (S02).

import (
	"io/fs"
	"strings"
	"syscall"

	"burrow/kernel/fsattr"
)

type xattrFS interface {
	Xattr(name, attr string) ([]byte, error)
	Xattrs(name string) ([]string, error)
	SetXattr(name, attr string, value []byte, how int) error
	RemoveXattr(name, attr string) error
}

// xattrTarget is the file a call names: a path (follow: a final link
// followed) or a descriptor's; "" with 0 is a descriptor with no path.
func (p *Process) xattrTarget(arg uint64, byFD, follow bool) (string, int64) {
	dirfd, nameVA := uint64(atFDCWDArg), arg
	if byFD {
		dirfd, nameVA = arg, 0
	}
	name, err := p.targetFollow(dirfd, nameVA, byFD, follow)
	if err != nil {
		return "", errno(err)
	}
	return name, 0
}

// xattrName reads an attribute's name.
func (p *Process) xattrName(va uint64) (string, int64) {
	s, err := p.mem.CString(va, fsattr.XattrNameMax+1)
	switch {
	case err == syscall.ENAMETOOLONG:
		return "", -int64(syscall.ERANGE)
	case err != nil:
		return "", -int64(syscall.EFAULT)
	case s == "":
		return "", -int64(syscall.ERANGE)
	}
	return s, 0
}

// xattrAllowed is Linux's check of attr on name for a read or a change.
func (p *Process) xattrAllowed(name, attr string, change bool) int64 {
	info, err := p.statPath(name, false)
	if err != nil {
		return errno(err)
	}
	c := p.Cred()
	if change && p.fileFlags(name)&(fsAppendFL|fsImmutableFL) != 0 {
		return -int64(syscall.EPERM)
	}
	hidden := -int64(syscall.ENODATA) // what a read is told where a change is EPERM
	if change {
		hidden = -int64(syscall.EPERM)
	}
	switch {
	case strings.HasPrefix(attr, "security."):
		need := capSysAdmin
		if attr == "security.capability" {
			need = capSetfcap
		}
		if change && !c.capable(need) {
			return -int64(syscall.EPERM)
		}
		return 0
	case strings.HasPrefix(attr, "trusted."):
		if !c.capable(capSysAdmin) {
			return hidden
		}
		return 0
	case strings.HasPrefix(attr, "user."):
		m := info.Mode()
		switch {
		case !m.IsRegular() && !m.IsDir():
			return hidden
		case m.IsDir() && m&fs.ModeSticky != 0 && change && !c.owns(info):
			return -int64(syscall.EPERM)
		}
		want := uint32(mayRead)
		if change {
			want = mayWrite
		}
		if !c.allows(info, want) {
			return -int64(syscall.EACCES)
		}
		return 0
	}
	return -int64(syscall.EOPNOTSUPP) // system.* (no ACLs) and unknown namespaces
}

func (p *Process) xattrs() (xattrFS, bool) {
	x, ok := p.files().(xattrFS)
	return x, ok
}

// getXattr answers getxattr for name.
func (p *Process) getXattr(name string, nameVA, valVA, size uint64) int64 {
	attr, e := p.xattrName(nameVA)
	if e != 0 {
		return e
	}
	x, ok := p.xattrs()
	if name == "" || !ok {
		return -int64(syscall.EOPNOTSUPP)
	}
	if e := p.xattrAllowed(name, attr, false); e != 0 {
		return e
	}
	v, err := x.Xattr(name, attr)
	switch {
	case err != nil:
		return errno(err)
	case size == 0:
		return int64(len(v))
	case uint64(len(v)) > size:
		return -int64(syscall.ERANGE)
	}
	if err := p.mem.CopyOut(valVA, v); err != nil {
		return -int64(syscall.EFAULT)
	}
	return int64(len(v))
}

// setXattr answers setxattr for name.
func (p *Process) setXattr(name string, nameVA, valVA, size, flags uint64) int64 {
	if flags&^(fsattr.XattrCreate|fsattr.XattrReplace) != 0 {
		return -int64(syscall.EINVAL)
	}
	attr, e := p.xattrName(nameVA)
	if e != 0 {
		return e
	}
	if size > fsattr.XattrSizeMax {
		return -int64(syscall.E2BIG)
	}
	v := make([]byte, size)
	if err := p.mem.CopyIn(valVA, v); err != nil {
		return -int64(syscall.EFAULT)
	}
	x, ok := p.xattrs()
	if name == "" || !ok {
		return -int64(syscall.EOPNOTSUPP)
	}
	if e := p.xattrAllowed(name, attr, true); e != 0 {
		return e
	}
	return p.xattrChanged(name, x.SetXattr(name, attr, v, int(flags)))
}

// removeXattr answers removexattr for name.
func (p *Process) removeXattr(name string, nameVA uint64) int64 {
	attr, e := p.xattrName(nameVA)
	if e != 0 {
		return e
	}
	x, ok := p.xattrs()
	if name == "" || !ok {
		return -int64(syscall.EOPNOTSUPP)
	}
	if e := p.xattrAllowed(name, attr, true); e != 0 {
		return e
	}
	return p.xattrChanged(name, x.RemoveXattr(name, attr))
}

func (p *Process) xattrChanged(name string, err error) int64 {
	if err != nil {
		return errno(err)
	}
	info, _ := p.statPath(name, false)
	p.sys.note(name, inAttrib, info != nil && info.IsDir())
	return 0
}
