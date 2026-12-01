package proc_test

// mount_test.go - W39-S01: mount(2), umount2(2) and chroot(2) over the
// real VFS: a tmpfs, a bind of a file and of a tree, read-only and noexec
// remounts, busy and lazy unmounts, the capability checks, and a chroot's
// "..", absolute links, getcwd and /proc-free escapes (PIT-162).

import (
	"io/fs"
	"syscall"
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/proc"
)

const (
	nrMount, nrUmount2, nrChroot = 165, 166, 161
	msRdonly, msNoexec           = 1, 8
	msRemount, msBind, msRec     = 32, 4096, 16384
	msShared, msPrivate, msSlave = 1 << 20, 1 << 18, 1 << 19
	mntDetach                    = 2
)

func mountRig(t *testing.T) (*rig, *proc.Process) {
	r, _ := vfsRig(t)
	r.sys.AddFSType("tmpfs", func(string, string, *proc.Process) (fs.FS, error) { return memfs.New(), nil })
	return r, r.spawn()
}

// mount calls mount(2) with strings staged in the scratch page.
func (r *rig) mount(p *proc.Process, src, target, kind string, flags uint64) int64 {
	var s, k uint64
	if src != "" {
		s = r.str(p, scratch+512, src)
	}
	if kind != "" {
		k = r.str(p, scratch+1024, kind)
	}
	return r.call(p, nrMount, s, r.str(p, scratch+1536, target), k, flags, 0)
}

func (r *rig) cwd(p *proc.Process) string {
	n := r.call(p, nrGetcwd, scratch+2048, 256)
	if n <= 0 {
		r.t.Fatalf("getcwd = %d", n)
	}
	b := make([]byte, n-1)
	p.Mem().CopyIn(scratch+2048, b)
	return string(b)
}

func TestMountTmpfsAndBind(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/m"), 0o755)
	if e := r.mount(p, "none", "/tmp/m", "tmpfs", 0); e != 0 {
		t.Fatalf("mount tmpfs = %d", e)
	}
	if fd := r.create(p, "/tmp/m/f", 0o644); fd < 0 {
		t.Fatalf("create in the tmpfs = %d", fd)
	}
	if e := r.mount(p, "none", "/tmp/m", "nofs", 0); e != -int64(syscall.ENODEV) {
		t.Errorf("an unknown kind = %d", e)
	}
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/b"), 0o755)
	if e := r.mount(p, "/tmp/m", "/tmp/b", "", msBind); e != 0 {
		t.Fatalf("bind = %d", e)
	}
	if e := r.mount(p, "", "/tmp/b", "", msRemount|msBind|msRdonly); e != 0 {
		t.Fatalf("read-only remount = %d", e)
	}
	if fd := r.create(p, "/tmp/b/g", 0o644); fd != -int64(syscall.EROFS) {
		t.Errorf("create through a read-only bind = %d, want EROFS", fd)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/b/f"), 0); fd < 0 {
		t.Errorf("read through a read-only bind = %d", fd)
	} else {
		r.call(p, nrClose, uint64(fd))
	}
	if e := r.mount(p, "/etc/motd", "/tmp/b", "", msBind); e != -int64(syscall.ENOTDIR) {
		t.Errorf("a file onto a directory = %d", e)
	}
	if e := r.mount(p, "", "/tmp/b", "", msShared); e != 0 { // W41-S04
		t.Errorf("MS_SHARED = %d", e)
	}
	if e := r.mount(p, "", "/tmp/b", "", msShared|msSlave); e != -int64(syscall.EINVAL) {
		t.Errorf("two propagation types at once = %d, want EINVAL", e)
	}
	if e := r.mount(p, "", "/etc", "", msShared); e != -int64(syscall.EINVAL) {
		t.Errorf("MS_SHARED on a directory that is no mount point = %d, want EINVAL", e)
	}
	if e := r.mount(p, "", "/tmp/b", "", msPrivate|msRec); e != 0 {
		t.Errorf("MS_PRIVATE = %d", e)
	}
	if e := r.mount(p, "", "/tmp", "", msPrivate|msRec); e != 0 {
		t.Errorf("MS_PRIVATE on a kernel mount = %d", e)
	}
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/b"), 0); e != 0 {
		t.Errorf("umount2 = %d", e)
	}
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/b"), 0); e != -int64(syscall.EINVAL) {
		t.Errorf("umount2 of no mount = %d", e)
	}
}

func TestUmountBusyAndDetach(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/m"), 0o755)
	r.mount(p, "none", "/tmp/m", "tmpfs", 0)
	fd := r.create(p, "/tmp/m/f", 0o644) // closed again
	fd = r.call(p, nrOpen, r.str(p, scratch, "/tmp/m/f"), 0)
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/m"), 0); e != -int64(syscall.EBUSY) {
		t.Errorf("umount2 with an open file = %d, want EBUSY", e)
	}
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/m"), mntDetach); e != 0 {
		t.Errorf("MNT_DETACH = %d", e)
	}
	if n := r.call(p, 0, uint64(fd), scratch, 16); n != 0 {
		t.Errorf("read of the detached file = %d, want 0 (it is empty)", n)
	}
	r.call(p, nrChdir, r.str(p, scratch, "/tmp/m"))
	r.mount(p, "none", "/tmp/m", "tmpfs", 0)
	// a working directory is a path here: the cwd at /tmp/m is in whatever is
	// mounted there now, so that mount is busy (Linux keeps the directory below)
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/m"), 0); e != -int64(syscall.EBUSY) {
		t.Errorf("umount2 of the cwd's mount = %d, want EBUSY", e)
	}
	r.call(p, nrChdir, r.str(p, scratch, "/"))
	r.call(p, nrClose, uint64(fd)) // its path names /tmp/m/f too
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/m"), 0); e != 0 {
		t.Errorf("umount2 once the cwd moved = %d", e)
	}
}

func TestNoexecAndCapabilities(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/bin"), 0o755)
	if e := r.mount(p, "/bin", "/tmp/bin", "", msBind); e != 0 {
		t.Fatalf("bind /bin = %d", e)
	}
	r.mount(p, "", "/tmp/bin", "", msRemount|msBind|msNoexec)
	if e := r.call(p, 59, r.str(p, scratch, "/tmp/bin/prog"), 0, 0); e != -int64(syscall.EACCES) {
		t.Errorf("execve on a noexec mount = %d, want EACCES", e)
	}
	u := r.user(1000)
	r.call(u, nrMkdir, r.str(u, scratch, "/tmp/u"), 0o755)
	if e := r.mount(u, "none", "/tmp/u", "tmpfs", 0); e != -int64(syscall.EPERM) {
		t.Errorf("mount by a user = %d", e)
	}
	if e := r.call(u, nrChroot, r.str(u, scratch, "/tmp")); e != -int64(syscall.EPERM) {
		t.Errorf("chroot by a user = %d", e)
	}
	if e := r.call(u, nrUmount2, r.str(u, scratch, "/tmp/bin"), 0); e != -int64(syscall.EPERM) {
		t.Errorf("umount2 by a user = %d", e)
	}
}

func TestChroot(t *testing.T) {
	r, p := mountRig(t)
	for _, d := range []string{"/tmp/r", "/tmp/r/etc", "/tmp/r/home"} {
		r.call(p, nrMkdir, r.str(p, scratch, d), 0o755)
	}
	fd := r.create(p, "/tmp/r/etc/motd", 0o644)
	r.call(p, nrSymlink, r.str(p, scratch, "/etc/motd"), r.str(p, scratch+256, "/tmp/r/abs"))
	if e := r.call(p, nrChroot, r.str(p, scratch, "/etc/motd")); e != -int64(syscall.ENOTDIR) {
		t.Errorf("chroot to a file = %d", e)
	}
	if e := r.call(p, nrChroot, r.str(p, scratch, "/tmp/r")); e != 0 {
		t.Fatalf("chroot = %d (fd %d)", e, fd)
	}
	if got := r.cwd(p); got != "(unreachable)/" {
		t.Errorf("cwd left outside the root = %q", got)
	}
	r.call(p, nrChdir, r.str(p, scratch, "/home"))
	if got := r.cwd(p); got != "/home" {
		t.Errorf("cwd inside = %q", got)
	}
	for _, name := range []string{"/../../etc/motd", "/home/../../../etc/motd", "/abs", "../../../../etc/motd"} {
		if e := r.call(p, nrStat, r.str(p, scratch, name), scratch+256); e != 0 {
			t.Errorf("stat %s inside = %d", name, e)
		}
		if mode := r.mode(p, nrStat, name); mode != 0o100000 {
			t.Errorf("%s inside is %o, want the root's regular motd", name, mode)
		}
	}
	if e := r.call(p, nrStat, r.str(p, scratch, "/bin/prog"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("/bin/prog outside the root = %d, want ENOENT", e)
	}
	r.str(p, scratch+3000, "/bin/prog")
	r.call(p, 57) // fork: the child keeps the root
	kid := r.newestThread(p.TID())
	if e := r.callAs(kid, nrStat, scratch+3000, scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("the child's /bin/prog = %d", e)
	}
}

func TestFileBindUnmount(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/a"), 0o755)
	r.create(p, "/tmp/a/file", 0o644)
	r.create(p, "/tmp/lone", 0o644)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/b"), 0o755)
	if e := r.mount(p, "/tmp/a", "/tmp/b", "", msBind); e != 0 { // as mounttest: a directory bound first
		t.Fatalf("dir bind = %d", e)
	}
	if e := r.mount(p, "/tmp/a/file", "/tmp/lone", "", msBind); e != 0 {
		t.Fatalf("file bind = %d", e)
	}
	w := r.call(p, nrOpen, r.str(p, scratch, "/tmp/a/file"), oWRONLY|oCREAT, 0o644)
	r.put(p, scratch+64, []byte("A"))
	if n := r.call(p, 1, uint64(w), scratch+64, 1); n != 1 {
		t.Fatalf("write = %d", n)
	}
	r.call(p, nrClose, uint64(w))
	fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/lone"), 0)
	if n := r.call(p, 0, uint64(fd), scratch+64, 16); fd < 0 || n != 1 {
		t.Errorf("read through the file bind: fd %d, read %d", fd, n)
	}
	r.call(p, nrClose, uint64(fd))
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp/lone"), 0); e != 0 {
		t.Errorf("umount of a file bind = %d", e)
	}
	fd = r.call(p, nrOpen, r.str(p, scratch, "/tmp/lone"), 0)
	if n := r.call(p, 0, uint64(fd), scratch, 16); fd < 0 || n != 0 {
		t.Errorf("the file below after umount: fd %d, read %d", fd, n)
	}
}
