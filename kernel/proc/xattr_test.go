package proc_test

// xattr_test.go - the extended-attribute calls (W41-S02) on a real VFS
// (memfs at /tmp): user attributes with the file's permissions, trusted
// ones root's and hidden from others, security ones written by root and
// read by all, ACL names and unknown namespaces refused, the flags, the
// sizes, the l and f forms, and a tree that keeps none. xattrtest checks
// the same on the host's Linux and on Burrow.

import (
	"strings"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	nrSetxattr, nrLsetxattr, nrFsetxattr            = 188, 189, 190
	nrGetxattr, nrLgetxattr, nrFgetxattr            = 191, 192, 193
	nrListxattr, nrFlistxattr, nrRemovexattr        = 194, 196, 197
	xName, xValue, xBuf                      uint64 = scratch + 512, scratch + 1024, scratch + 2048
)

func (r *rig) setx(p *proc.Process, nr uint64, target uint64, name, value string, flags uint64) int64 {
	r.str(p, xName, name)
	r.put(p, xValue, []byte(value))
	return r.call(p, nr, target, xName, xValue, uint64(len(value)), flags)
}

func (r *rig) getx(p *proc.Process, nr uint64, target uint64, name string, size uint64) (string, int64) {
	r.str(p, xName, name)
	n := r.call(p, nr, target, xName, xBuf, size)
	if n <= 0 || size == 0 {
		return "", n
	}
	b := make([]byte, n)
	p.Mem().CopyIn(xBuf, b)
	return string(b), n
}

func (r *rig) listx(p *proc.Process, path string) (string, int64) {
	n := r.call(p, nrListxattr, r.str(p, scratch, path), xBuf, 1024)
	if n <= 0 {
		return "", n
	}
	b := make([]byte, n)
	p.Mem().CopyIn(xBuf, b)
	return strings.ReplaceAll(string(b), "\x00", " "), n
}

func TestXattrCalls(t *testing.T) {
	r, root := permRig(t)
	u := r.user(1000)
	r.create(root, "/tmp/roots", 0o644)
	r.create(u, "/tmp/mine", 0o644)
	at := func(p *proc.Process, path string) uint64 { return r.str(p, scratch, path) }
	want := func(what string, got, w int64) {
		t.Helper()
		if got != w {
			t.Errorf("%s = %d, want %d", what, got, w)
		}
	}
	e := func(n syscall.Errno) int64 { return -int64(n) }

	want("user sets user.a on its file", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "user.a", "hello", 0), 0)
	if v, n := r.getx(u, nrGetxattr, at(u, "/tmp/mine"), "user.a", 64); v != "hello" || n != 5 {
		t.Errorf("getxattr = %q, %d", v, n)
	}
	_, n := r.getx(u, nrGetxattr, at(u, "/tmp/mine"), "user.a", 0)
	want("getxattr's size", n, 5)
	_, n = r.getx(u, nrGetxattr, at(u, "/tmp/mine"), "user.a", 2)
	want("getxattr into 2 bytes", n, e(syscall.ERANGE))
	_, n = r.getx(u, nrGetxattr, at(u, "/tmp/mine"), "user.none", 64)
	want("a missing one", n, e(syscall.ENODATA))
	want("user.a on root's file", r.setx(u, nrSetxattr, at(u, "/tmp/roots"), "user.a", "x", 0), e(syscall.EACCES))
	want("create over one", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "user.a", "x", 1), e(syscall.EEXIST))
	want("replace a missing one", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "user.b", "x", 2), e(syscall.ENODATA))
	want("unknown flags", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "user.b", "x", 4), e(syscall.EINVAL))
	want("an empty name", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "", "x", 0), e(syscall.ERANGE))
	want("a 256-byte name", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "user."+strings.Repeat("n", 251), "x", 0), e(syscall.ERANGE))
	r.str(u, xName, "user.big")
	want("a value over 64 KiB", r.call(u, nrSetxattr, at(u, "/tmp/mine"), xName, xValue, 65537, 0), e(syscall.E2BIG))
	want("an ACL", r.setx(root, nrSetxattr, at(root, "/tmp/mine"), "system.posix_acl_access", "x", 0), e(syscall.EOPNOTSUPP))
	want("an unknown namespace", r.setx(root, nrSetxattr, at(root, "/tmp/mine"), "other.x", "x", 0), e(syscall.EOPNOTSUPP))

	want("user sets trusted", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "trusted.t", "x", 0), e(syscall.EPERM))
	want("root sets trusted", r.setx(root, nrSetxattr, at(root, "/tmp/mine"), "trusted.t", "tt", 0), 0)
	_, n = r.getx(u, nrGetxattr, at(u, "/tmp/mine"), "trusted.t", 64)
	want("user reads trusted", n, e(syscall.ENODATA))
	want("user sets security", r.setx(u, nrSetxattr, at(u, "/tmp/mine"), "security.s", "x", 0), e(syscall.EPERM))
	want("root sets security", r.setx(root, nrSetxattr, at(root, "/tmp/mine"), "security.s", "ss", 0), 0)
	if v, _ := r.getx(u, nrGetxattr, at(u, "/tmp/mine"), "security.s", 64); v != "ss" {
		t.Errorf("user reads security.s: %q", v)
	}
	if l, _ := r.listx(u, "/tmp/mine"); l != "security.s user.a " {
		t.Errorf("user's list: %q", l)
	}
	if l, _ := r.listx(root, "/tmp/mine"); l != "security.s trusted.t user.a " {
		t.Errorf("root's list: %q", l)
	}

	r.str(u, scratch+256, "/tmp/mine") // a link to it: the l forms name the link
	want("symlink", r.call(u, 88, scratch+256, at(u, "/tmp/link")), 0)
	want("user.* on a link itself", r.setx(u, nrLsetxattr, at(u, "/tmp/link"), "user.l", "x", 0), e(syscall.EPERM))
	_, n = r.getx(u, nrLgetxattr, at(u, "/tmp/link"), "user.a", 64)
	want("lgetxattr of a link", n, e(syscall.ENODATA))
	want("setxattr through the link", r.setx(u, nrSetxattr, at(u, "/tmp/link"), "user.b", "via", 0), 0)

	fd := r.call(u, nrOpen, at(u, "/tmp/mine"), 0, 0)
	if v, _ := r.getx(u, nrFgetxattr, uint64(fd), "user.b", 64); v != "via" {
		t.Errorf("fgetxattr = %q", v)
	}
	want("fsetxattr", r.setx(u, nrFsetxattr, uint64(fd), "user.c", "fd", 0), 0)
	r.str(u, xName, "user.c")
	want("removexattr", r.call(u, nrRemovexattr, at(u, "/tmp/mine"), xName), 0)
	want("removexattr again", r.call(u, nrRemovexattr, at(u, "/tmp/mine"), xName), e(syscall.ENODATA))

	r.call(u, 22, scratch) // a pipe: no path
	_, n = r.getx(u, nrFgetxattr, 4, "user.a", 64)
	want("fgetxattr on a pipe", n, e(syscall.EOPNOTSUPP))
	want("flistxattr on a pipe", r.call(u, nrFlistxattr, 4, xBuf, 64), 0)
	want("flistxattr on a bad fd", r.call(u, nrFlistxattr, 99, xBuf, 64), e(syscall.EBADF))
}
