package proc_test

// utimes_test.go - what CPython's first boot on Burrow found (W29-S02):
// utimensat sets times with Linux's permission rules, the FIONBIO family of
// ioctls works on any file, and musl's sem_open can link a /dev/shm object
// to its name.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	nrUtimensat, nrIoctl = 280, 16 // nrOpen, nrStat, nrUnlink: perm_test.go
	utimeOmit            = 1<<30 - 2
	atFdcwd              = uint64(0xFFFFFF9C)
)

// times reads st_atime and st_mtime of path.
func (r *rig) times(p *proc.Process, path string) (atime, mtime int64) {
	if e := r.call(p, nrStat, r.str(p, scratch, path), scratch+256); e != 0 {
		r.t.Fatalf("stat %s = %d", path, e)
	}
	return int64(le.Uint64(read(p, scratch+256+72, 8))), int64(le.Uint64(read(p, scratch+256+88, 8)))
}

// utimes calls utimensat on path with two timespecs (nil: NULL).
func (r *rig) utimes(p *proc.Process, path string, ts []int64, flags uint64) int64 {
	timesVA := uint64(0)
	if ts != nil {
		b := make([]byte, 32)
		for i, v := range ts {
			le.PutUint64(b[8*i:], uint64(v))
		}
		r.put(p, scratch+1024, b)
		timesVA = scratch + 1024
	}
	return r.call(p, nrUtimensat, atFdcwd, r.str(p, scratch, path), timesVA, flags)
}

func TestUtimensatSetsTimes(t *testing.T) {
	r, root := permRig(t)
	fd := r.create(root, "/tmp/u", 0o644)
	if e := r.utimes(root, "/tmp/u", []int64{1_000_000_000, 0, 1_000_000_005, 0}, 0); e != 0 {
		t.Fatalf("utimensat = %d", e)
	}
	if a, m := r.times(root, "/tmp/u"); a != 1_000_000_000 || m != 1_000_000_005 {
		t.Errorf("times %d %d, want 1000000000 1000000005", a, m)
	}
	r.utimes(root, "/tmp/u", []int64{0, utimeOmit, 1_200_000_000, 0}, 0)
	if a, m := r.times(root, "/tmp/u"); a != 1_000_000_000 || m != 1_200_000_000 {
		t.Errorf("UTIME_OMIT: times %d %d", a, m)
	}
	now := time.Now().Unix()
	r.utimes(root, "/tmp/u", nil, 0)
	if _, m := r.times(root, "/tmp/u"); m < now || m > now+2 {
		t.Errorf("NULL times: mtime %d, want about %d", m, now)
	}
	r.call(root, nrUtimensat, uint64(fd), 0, 0, 0) // futimens on the descriptor
	if e := r.utimes(root, "/tmp/u", []int64{0, 1e9, 0, 0}, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("nanoseconds out of range = %d, want EINVAL", e)
	}
	if e := r.utimes(root, "/tmp/u", nil, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("unknown flags = %d, want EINVAL", e)
	}
	if e := r.utimes(root, "/etc/motd", nil, 0); e != -int64(syscall.EROFS) {
		t.Errorf("the initrd = %d, want EROFS", e)
	}
}

// Another user may set the time to now only with write permission, and an
// explicit time not at all; UTIME_OMIT twice asks nothing.
func TestUtimensatPermissions(t *testing.T) {
	r, root := permRig(t)
	r.create(root, "/tmp/private", 0o644)
	r.create(root, "/tmp/shared", 0o666)
	r.call(root, nrChmod, r.str(root, scratch, "/tmp/shared"), 0o666) // past the umask
	u := r.user(1000)
	if e := r.utimes(u, "/tmp/private", nil, 0); e != -int64(syscall.EACCES) {
		t.Errorf("now on a file it cannot write = %d, want EACCES", e)
	}
	if e := r.utimes(u, "/tmp/shared", nil, 0); e != 0 {
		t.Errorf("now on a file it can write = %d", e)
	}
	if e := r.utimes(u, "/tmp/shared", []int64{5, 0, 5, 0}, 0); e != -int64(syscall.EPERM) {
		t.Errorf("an explicit time on another's file = %d, want EPERM", e)
	}
	if e := r.utimes(u, "/tmp/private", []int64{0, utimeOmit, 0, utimeOmit}, 0); e != 0 {
		t.Errorf("UTIME_OMIT twice = %d", e)
	}
}

// FIONBIO makes a pipe non-blocking (CPython's os.set_blocking and
// socket.settimeout); FIOCLEX and FIONCLEX set the close-on-exec flag.
func TestFileIoctls(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 22, scratch) // pipe: 3 and 4
	one := make([]byte, 4)
	le.PutUint32(one, 1)
	r.put(p, scratch+64, one)
	if e := r.call(p, nrIoctl, 3, 0x5421, scratch+64); e != 0 { // FIONBIO
		t.Fatalf("FIONBIO = %d", e)
	}
	if e := r.call(p, 0, 3, scratch+128, 8); e != -int64(syscall.EAGAIN) {
		t.Errorf("read of an empty non-blocking pipe = %d, want EAGAIN", e)
	}
	if fl := r.call(p, 72, 3, 3); fl&0o4000 == 0 { // F_GETFL: O_NONBLOCK
		t.Errorf("F_GETFL = %#o, no O_NONBLOCK", fl)
	}
	r.call(p, nrIoctl, 4, 0x5451, 0) // FIOCLEX
	if fd := r.call(p, 72, 4, 1); fd != 1 {
		t.Errorf("F_GETFD after FIOCLEX = %d", fd)
	}
	r.call(p, nrIoctl, 4, 0x5450, 0) // FIONCLEX
	if fd := r.call(p, 72, 4, 1); fd != 0 {
		t.Errorf("F_GETFD after FIONCLEX = %d", fd)
	}
	if e := r.call(p, nrIoctl, 99, 0x5421, scratch+64); e != -int64(syscall.EBADF) {
		t.Errorf("FIONBIO on a bad fd = %d, want EBADF", e)
	}
}

// sem_open's way to a semaphore: a temporary object, linked to its name,
// the temporary name unlinked; the object keeps its bytes under the new one.
func TestShmLink(t *testing.T) {
	r, root := permRig(t)
	p := root
	fd := r.call(p, nrOpen, r.str(p, scratch, "/dev/shm/tmp-1"), 0x40|0x80|2, 0o600) // O_CREAT|O_EXCL|O_RDWR
	if fd < 0 {
		t.Fatalf("open = %d", fd)
	}
	r.put(p, scratch+512, []byte("sem!"))
	r.call(p, 1, uint64(fd), scratch+512, 4)
	link := func(from, to string) int64 {
		return r.call(p, nrLink, r.str(p, scratch, from), r.str(p, scratch+256, to))
	}
	if e := link("/dev/shm/tmp-1", "/dev/shm/sem.x"); e != 0 {
		t.Fatalf("link = %d", e)
	}
	if e := link("/dev/shm/tmp-1", "/dev/shm/sem.x"); e != -int64(syscall.EEXIST) {
		t.Errorf("link to a name in use = %d, want EEXIST", e)
	}
	if e := link("/dev/shm/none", "/dev/shm/sem.y"); e != -int64(syscall.ENOENT) {
		t.Errorf("link from no object = %d, want ENOENT", e)
	}
	if e := link("/dev/shm/tmp-1", "/tmp/sem"); e != -int64(syscall.EXDEV) {
		t.Errorf("link out of /dev/shm = %d, want EXDEV", e)
	}
	r.call(p, nrUnlink, r.str(p, scratch, "/dev/shm/tmp-1"))
	r.call(p, 3, uint64(fd))
	fd = r.call(p, nrOpen, r.str(p, scratch, "/dev/shm/sem.x"), 2, 0)
	if n := r.call(p, 0, uint64(fd), scratch+600, 4); n != 4 || string(read(p, scratch+600, 4)) != "sem!" {
		t.Errorf("read under the new name = %d %q", n, read(p, scratch+600, 4))
	}
}

// TestUtimensatNofollowOnADanglingLink: AT_SYMLINK_NOFOLLOW sets a links

// TestUtimensatNofollowOnADanglingLink: AT_SYMLINK_NOFOLLOW sets a link's
// own times, so a link to nothing is fine (shutil.copystat of a link).
func TestUtimensatNofollowOnADanglingLink(t *testing.T) {
	r, root := permRig(t)
	if e := r.call(root, 88, r.str(root, scratch, "/tmp/nothing"), r.str(root, scratch+512, "/tmp/dangle")); e != 0 { // symlink
		t.Fatalf("symlink = %d", e)
	}
	if e := r.utimes(root, "/tmp/dangle", []int64{5, 0, 5, 0}, 0x100); e != 0 {
		t.Errorf("utimensat(AT_SYMLINK_NOFOLLOW) on a dangling link = %d", e)
	}
	if e := r.utimes(root, "/tmp/dangle", []int64{5, 0, 5, 0}, 0); e != -int64(syscall.ENOENT) {
		t.Errorf("utimensat following a dangling link = %d, want ENOENT", e)
	}
}
