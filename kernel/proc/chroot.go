package proc

// chroot.go - a process's root directory (W39-S01): chroot(2) with
// CAP_SYS_CHROOT gives the caller a root of its own, which fork copies and
// execve keeps. Every absolute path the process names starts there, the
// walker stops ".." at it and starts absolute links from it (vfs.Caller's
// Root), a dynamic program's loader is found under it, and getcwd and
// /proc's links name paths as seen from it. As on Linux, chroot does not
// move the working directory: a cwd left outside the new root can still
// reach the rest of the tree, which is why jails pivot_root (S02). Never
// lets a process without CAP_SYS_CHROOT change its root.
// Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"strings"
	"syscall"

	"burrow/kernel/vfs"
)

// root is the process's root directory, an absolute path ("/" unless chrooted).
func (p *Process) root() string {
	if r := p.rootDir.Load(); r != nil {
		return *r
	}
	return "/"
}

// setRoot gives the process the root dir (an absolute, link-free path).
func (p *Process) setRoot(dir string) { p.rootDir.Store(&dir) }

// fromRoot is an absolute name the process gave, as a path from the tree's root.
func (p *Process) fromRoot(name string) string {
	if r := p.root(); r != "/" {
		return r + name
	}
	return name
}

// seenFrom is p (an absolute path from the tree's root) as a process whose
// root is root names it; ok is false for a path outside that root.
func seenFrom(root, p string) (string, bool) {
	switch {
	case root == "/" || root == "":
		return p, true
	case p == root:
		return "/", true
	case strings.HasPrefix(p, root+"/"):
		return p[len(root):], true
	}
	return p, false
}

func sysChrootFn(p *Process, a [6]uint64) (int64, bool) {
	c := p.Cred()
	if !c.nsCapable(c.User, capSysChroot) { // W41-S08: in its user namespace
		return ok(-int64(syscall.EPERM))
	}
	name, err := p.at(uint64(atFDCWD&0xFFFFFFFF), a[0])
	if err != nil {
		return ok(errno(err))
	}
	info, err := p.statPath(name, true)
	switch {
	case err != nil:
		return ok(errno(err))
	case !info.IsDir():
		return ok(-int64(syscall.ENOTDIR))
	}
	if err := p.permit(&c, name, mayExec); err != nil {
		return ok(errno(err))
	}
	dir := "/"
	if n := vfs.Clean(name); n != "." {
		dir += n
	}
	p.setRoot(dir)
	return ok(0)
}

func init() { table[161] = sysChrootFn }
