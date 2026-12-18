package proc_test

// alpinegaps_test.go - W52-S02, the calls Alpine's programs make that
// Burrow lacked: openat2 (its checks, RESOLVE_IN_ROOT, BENEATH,
// NO_SYMLINKS, NO_XDEV), mount_setattr (read-only on and off, recursive,
// on an O_PATH descriptor, refusals), fchmodat2 (a link is EOPNOTSUPP),
// preadv2 and pwritev2 (offset -1, RWF_APPEND and RWF_NOAPPEND, refused
// flags) and readahead. Each as Linux answers (user/alpinegaps.c checks
// the same on the host's Linux and on Burrow).

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	nrOpenat2, nrMountSetattr, nrFchmodat2   = 437, 442, 452
	nrPreadv2, nrPwritev2, nrReadahead       = 327, 328, 187
	nrRead, nrWrite, nrLseek                 = 0, 1, 8
	oRDONLY, oRDWR, oTRUNC, oAPPEND, oDIR    = 0, 2, 0o1000, 0o2000, 0o200000
	oPATH                                    = 0o10000000
	resNoXDev, resNoSymlinks                 = 0x01, 0x04
	resBeneath, resInRoot, resCached         = 0x08, 0x10, 0x20
	atSymNofollow, atEmptyPath, atRecursive  = 0x100, 0x1000, 0x8000
	attrRdonly, attrIdmap                    = 0x1, 0x100000
	rwfDsync, rwfNowait, rwfAppend, rwfNoapp = 0x2, 0x8, 0x10, 0x20
)

// write makes path hold data (as p).
func (r *rig) write(p *proc.Process, path, data string) {
	fd := r.call(p, nrOpen, r.str(p, scratch, path), oWRONLY|oCREAT|oTRUNC, 0o644)
	if fd < 0 {
		r.t.Fatalf("open %s = %d", path, fd)
	}
	r.put(p, scratch+512, []byte(data))
	r.call(p, nrWrite, uint64(fd), scratch+512, uint64(len(data)))
	r.call(p, nrClose, uint64(fd))
}

// how stages a struct open_how of size bytes (the tail zero, or bad).
func (r *rig) how(p *proc.Process, flags, mode, resolve uint64, size int, badTail bool) uint64 {
	b := make([]byte, max(size, 24)) // a short size is still passed as size
	le.PutUint64(b, flags)
	le.PutUint64(b[8:], mode)
	le.PutUint64(b[16:], resolve)
	if badTail {
		b[size-1] = 1
	}
	r.put(p, scratch+3072, b)
	return scratch + 3072
}

// openat2 opens name from dirfd with resolve, read-only.
func (r *rig) openat2(p *proc.Process, dirfd uint64, name string, resolve uint64) int64 {
	return r.call(p, nrOpenat2, dirfd, r.str(p, scratch+2048, name), r.how(p, oRDONLY, 0, resolve, 24, false), 24)
}

// slurp reads what fd holds (up to 64 bytes).
func (r *rig) slurp(p *proc.Process, fd int64) string {
	n := r.call(p, nrRead, uint64(fd), scratch+1024, 64)
	if n < 0 {
		r.t.Fatalf("read = %d", n)
	}
	return string(read(p, scratch+1024, int(n)))
}

// inRootTree makes /tmp/r/etc/f, a link /tmp/r/abs -> /etc and /tmp/r/up -> ../..
// and returns a directory descriptor of /tmp/r.
func inRootTree(r *rig, p *proc.Process) uint64 {
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/r"), 0o755)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/r/etc"), 0o755)
	r.write(p, "/tmp/r/etc/f", "inside")
	r.call(p, nrSymlink, r.str(p, scratch, "/etc"), r.str(p, scratch+256, "/tmp/r/abs"))
	r.call(p, nrSymlink, r.str(p, scratch, "../.."), r.str(p, scratch+256, "/tmp/r/up"))
	return uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/r"), oRDONLY|oDIR, 0))
}

func TestOpenat2Checks(t *testing.T) {
	r, p := mountRig(t)
	name := r.str(p, scratch+2048, "/etc/motd")
	for _, c := range []struct {
		what                 string
		flags, mode, resolve uint64
		size                 int
		bad                  bool
		want                 int64
	}{
		{"a short struct", 0, 0, 0, 16, false, -int64(syscall.EINVAL)},
		{"a longer struct, zero tail", 0, 0, 0, 40, false, 3},
		{"a longer struct, non-zero tail", 0, 0, 0, 40, true, -int64(syscall.E2BIG)},
		{"an unknown flag", 0x1000000, 0, 0, 24, false, -int64(syscall.EINVAL)},
		{"flags above 32 bits", 1 << 40, 0, 0, 24, false, -int64(syscall.EINVAL)},
		{"a mode without O_CREAT", 0, 0o644, 0, 24, false, -int64(syscall.EINVAL)},
		{"O_PATH with O_TRUNC", oPATH | oTRUNC, 0, 0, 24, false, -int64(syscall.EINVAL)},
		{"an unknown resolve bit", 0, 0, 0x40, 24, false, -int64(syscall.EINVAL)},
		{"BENEATH and IN_ROOT", 0, 0, resBeneath | resInRoot, 24, false, -int64(syscall.EINVAL)},
		{"RESOLVE_CACHED", 0, 0, resCached, 24, false, -int64(syscall.EAGAIN)},
	} {
		got := r.call(p, nrOpenat2, atFDCWD, name, r.how(p, c.flags, c.mode, c.resolve, c.size, c.bad), uint64(c.size))
		if got >= 0 {
			r.call(p, nrClose, uint64(got))
		}
		if got != c.want {
			t.Errorf("openat2 with %s = %d, want %d", c.what, got, c.want)
		}
	}
}

func TestOpenat2InRoot(t *testing.T) {
	r, p := mountRig(t)
	d := inRootTree(r, p)
	for _, name := range []string{"/etc/f", "abs/f", "up/etc/f", "../../../etc/f"} {
		fd := r.openat2(p, d, name, resInRoot)
		if fd < 0 {
			t.Errorf("openat2(IN_ROOT, %q) = %d", name, fd)
			continue
		}
		if got := r.slurp(p, fd); got != "inside" {
			t.Errorf("openat2(IN_ROOT, %q) read %q, want the file inside the root", name, got)
		}
		r.call(p, nrClose, uint64(fd))
	}
	if fd := r.openat2(p, d, "/etc/motd", resInRoot); fd != -int64(syscall.ENOENT) {
		t.Errorf("openat2(IN_ROOT, /etc/motd) = %d, want ENOENT (the host's /etc is outside)", fd)
	}
}

func TestOpenat2Beneath(t *testing.T) {
	r, p := mountRig(t)
	d := inRootTree(r, p)
	for _, c := range []struct {
		name    string
		resolve uint64
		want    syscall.Errno
	}{
		{"etc/f", resBeneath, 0},
		{"etc/../etc/f", resBeneath, 0},
		{"../r/etc/f", resBeneath, syscall.EXDEV},
		{"/etc/f", resBeneath, syscall.EXDEV},
		{"abs/f", resBeneath, syscall.EXDEV},
		{"up/etc/f", resBeneath, syscall.EXDEV},
		{"abs/f", resNoSymlinks, syscall.ELOOP},
		{"etc/f", resNoSymlinks, 0},
	} {
		fd := r.openat2(p, d, c.name, c.resolve)
		switch {
		case c.want == 0 && fd < 0:
			t.Errorf("openat2(%#x, %q) = %d", c.resolve, c.name, fd)
		case c.want != 0 && fd != -int64(c.want):
			t.Errorf("openat2(%#x, %q) = %d, want %v", c.resolve, c.name, fd, c.want)
		}
		if fd >= 0 {
			r.call(p, nrClose, uint64(fd))
		}
	}
}

func TestOpenat2NoXDev(t *testing.T) {
	r, p := mountRig(t)
	inRootTree(r, p)
	root := uint64(r.call(p, nrOpen, r.str(p, scratch, "/"), oRDONLY|oDIR, 0))
	if fd := r.openat2(p, root, "etc/motd", resNoXDev); fd < 0 {
		t.Errorf("openat2(NO_XDEV, etc/motd) = %d", fd)
	}
	if fd := r.openat2(p, root, "tmp/r/etc/f", resNoXDev); fd != -int64(syscall.EXDEV) {
		t.Errorf("openat2(NO_XDEV) across /tmp's mount = %d, want EXDEV", fd)
	}
}

// setattr calls mount_setattr(dfd, path, flags, {set, clr}, size).
func (r *rig) setattr(p *proc.Process, dfd uint64, path string, flags, set, clr uint64, size int) int64 {
	b := make([]byte, max(size, 32))
	le.PutUint64(b, set)
	le.PutUint64(b[8:], clr)
	r.put(p, scratch+3072, b)
	return r.call(p, nrMountSetattr, dfd, r.str(p, scratch+2048, path), flags, scratch+3072, uint64(size))
}

func TestMountSetattr(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/m"), 0o755)
	r.mount(p, "none", "/tmp/m", "tmpfs", 0)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/m/sub"), 0o755)
	r.mount(p, "none", "/tmp/m/sub", "tmpfs", 0)
	if e := r.setattr(p, atFDCWD, "/tmp/m", 0, attrRdonly, 0, 32); e != 0 {
		t.Fatalf("mount_setattr RDONLY = %d", e)
	}
	if fd := r.create(p, "/tmp/m/f", 0o644); fd != -int64(syscall.EROFS) {
		t.Errorf("create on a read-only mount = %d, want EROFS", fd)
	}
	if fd := r.create(p, "/tmp/m/sub/f", 0o644); fd < 0 {
		t.Errorf("create below, not recursive = %d", fd)
	}
	pfd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/m"), oPATH, 0))
	if e := r.setattr(p, pfd, "", atEmptyPath|atRecursive, attrRdonly, 0, 32); e != 0 {
		t.Fatalf("mount_setattr AT_EMPTY_PATH|AT_RECURSIVE = %d", e)
	}
	if fd := r.create(p, "/tmp/m/sub/g", 0o644); fd != -int64(syscall.EROFS) {
		t.Errorf("create below a recursive read-only = %d, want EROFS", fd)
	}
	if e := r.setattr(p, atFDCWD, "/tmp/m", atRecursive, 0, attrRdonly, 32); e != 0 {
		t.Fatalf("mount_setattr clearing RDONLY = %d", e)
	}
	if fd := r.create(p, "/tmp/m/sub/h", 0o644); fd < 0 {
		t.Errorf("create after clearing = %d", fd)
	}
	for _, c := range []struct {
		what       string
		path       string
		flags, set uint64
		size       int
		want       syscall.Errno
	}{
		{"not a mount point", "/tmp/m/sub/h", 0, attrRdonly, 32, syscall.EINVAL},
		{"MOUNT_ATTR_IDMAP", "/tmp/m", 0, attrIdmap, 32, syscall.EINVAL},
		{"a short struct", "/tmp/m", 0, attrRdonly, 24, syscall.EINVAL},
		{"an unknown flag", "/tmp/m", 0x1, attrRdonly, 32, syscall.EINVAL},
		{"an atime mode without clearing", "/tmp/m", 0, 0x10, 32, syscall.EINVAL},
	} {
		if e := r.setattr(p, atFDCWD, c.path, c.flags, c.set, 0, c.size); e != -int64(c.want) {
			t.Errorf("mount_setattr with %s = %d, want %v", c.what, e, c.want)
		}
	}
	u := r.user(1000)
	if e := r.setattr(u, atFDCWD, "/tmp/m", 0, attrRdonly, 0, 32); e != -int64(syscall.EPERM) {
		t.Errorf("mount_setattr by a user = %d, want EPERM", e)
	}
}

func TestFchmodat2(t *testing.T) {
	r, p := mountRig(t)
	r.write(p, "/tmp/f", "x")
	r.call(p, nrSymlink, r.str(p, scratch, "/tmp/f"), r.str(p, scratch+256, "/tmp/l"))
	if e := r.call(p, nrFchmodat2, atFDCWD, r.str(p, scratch, "/tmp/l"), 0o600, atSymNofollow); e != -int64(syscall.EOPNOTSUPP) {
		t.Errorf("fchmodat2 NOFOLLOW of a link = %d, want EOPNOTSUPP", e)
	}
	if e := r.call(p, nrFchmodat2, atFDCWD, r.str(p, scratch, "/tmp/f"), 0o600, atSymNofollow); e != 0 {
		t.Errorf("fchmodat2 NOFOLLOW of a file = %d", e)
	}
	if mode, _, _ := r.statOf(p, "/tmp/f"); mode&0o777 != 0o600 {
		t.Errorf("mode after fchmodat2 = %o", mode)
	}
	if e := r.call(p, nrFchmodat2, atFDCWD, r.str(p, scratch, "/tmp/l"), 0o640, 0); e != 0 {
		t.Errorf("fchmodat2 following the link = %d", e)
	}
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/f"), oRDONLY, 0))
	if e := r.call(p, nrFchmodat2, fd, r.str(p, scratch, ""), 0o604, atEmptyPath); e != 0 {
		t.Errorf("fchmodat2 AT_EMPTY_PATH = %d", e)
	}
	if mode, _, _ := r.statOf(p, "/tmp/f"); mode&0o777 != 0o604 {
		t.Errorf("mode after AT_EMPTY_PATH = %o", mode)
	}
	if e := r.call(p, nrFchmodat2, atFDCWD, r.str(p, scratch, "/tmp/f"), 0o600, 0x200); e != -int64(syscall.EINVAL) {
		t.Errorf("fchmodat2 with AT_REMOVEDIR = %d, want EINVAL", e)
	}
}

func TestPrwv2AndReadahead(t *testing.T) {
	r, p := mountRig(t)
	r.write(p, "/tmp/v", "abcdef")
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/v"), oRDWR|oAPPEND, 0))
	iov := func(s string) uint64 {
		r.put(p, scratch+512, []byte(s))
		b := make([]byte, 16)
		le.PutUint64(b, scratch+512)
		le.PutUint64(b[8:], uint64(len(s)))
		r.put(p, scratch+1536, b)
		return scratch + 1536
	}
	if n := r.call(p, nrPwritev2, fd, iov("XY"), 1, 1, 0, rwfNoapp|rwfDsync); n != 2 {
		t.Fatalf("pwritev2 NOAPPEND at 1 = %d", n)
	}
	if n := r.call(p, nrPwritev2, fd, iov("Z"), 1, 0, 0, rwfAppend); n != 1 {
		t.Fatalf("pwritev2 APPEND = %d", n)
	}
	if n := r.call(p, nrPwritev2, fd, iov("Q"), 1, 0, 0, rwfNowait); n != -int64(syscall.EOPNOTSUPP) {
		t.Errorf("pwritev2 NOWAIT = %d, want EOPNOTSUPP", n)
	}
	r.call(p, nrLseek, fd, 2, 0)
	b := make([]byte, 16)
	le.PutUint64(b, scratch+512)
	le.PutUint64(b[8:], 16)
	r.put(p, scratch+1536, b)
	if n := r.call(p, nrPreadv2, fd, scratch+1536, 1, ^uint64(0), 0, 0); n != 5 {
		t.Fatalf("preadv2 at -1 = %d, want 5", n)
	}
	if got := string(read(p, scratch+512, 5)); got != "YdefZ" {
		t.Errorf("preadv2 at -1 read %q, want %q", got, "YdefZ")
	}
	if pos := r.call(p, nrLseek, fd, 0, 1); pos != 7 {
		t.Errorf("preadv2 at -1 left the position at %d, want 7", pos)
	}
	if e := r.call(p, nrReadahead, fd, 0, 4096); e != 0 {
		t.Errorf("readahead = %d", e)
	}
	r.call(p, 22, scratch+3000) // pipe
	if e := r.call(p, nrReadahead, uint64(le.Uint32(read(p, scratch+3000, 4))), 0, 10); e != -int64(syscall.EINVAL) {
		t.Errorf("readahead of a pipe = %d, want EINVAL", e)
	}
	if e := r.call(p, nrReadahead, 99, 0, 10); e != -int64(syscall.EBADF) {
		t.Errorf("readahead of no descriptor = %d, want EBADF", e)
	}
}
