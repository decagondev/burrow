package proc_test

// morecalls_test.go - W29-S03, what CPython's tests found missing:
// preadv/pwritev at an offset, fallocate growing a file (and refusing
// what it cannot do), sched_get_priority_max/min, sched_getaffinity of a
// pid that is not there, pidfd_send_signal on a file that is not a pidfd,
// and fstat of an open named pipe describing its node.

import (
	"strconv"
	"syscall"
	"testing"

	"burrow/kernel/procfs"
)

func TestPreadvPwritev(t *testing.T) {
	r, p := permRig(t)
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/v"), 2|oCREAT, 0o644))
	r.put(p, scratch+512, []byte("abcdefgh"))
	iov := make([]byte, 32) // {scratch+512, 3}, {scratch+515, 5}
	le.PutUint64(iov[0:], scratch+512)
	le.PutUint64(iov[8:], 3)
	le.PutUint64(iov[16:], scratch+515)
	le.PutUint64(iov[24:], 5)
	r.put(p, scratch+1024, iov)
	if n := r.call(p, 296, fd, scratch+1024, 2, 2); n != 8 { // pwritev at 2
		t.Fatalf("pwritev = %d", n)
	}
	if pos := r.call(p, 8, fd, 0, 1); pos != 0 {
		t.Errorf("pwritev moved the position to %d", pos)
	}
	r.put(p, scratch+512, make([]byte, 8))
	if n := r.call(p, 295, fd, scratch+1024, 2, 4); n != 6 { // preadv at 4
		t.Fatalf("preadv = %d, want 6", n)
	}
	if got := string(read(p, scratch+512, 6)); got != "cdefgh" {
		t.Errorf("preadv read %q", got)
	}
}

func TestFallocate(t *testing.T) {
	r, p := permRig(t)
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/f"), 2|oCREAT, 0o644))
	if e := r.call(p, 285, fd, 0, 100, 900); e != 0 {
		t.Fatalf("fallocate = %d", e)
	}
	if size := r.call(p, 8, fd, 0, 2); size != 1000 { // lseek(SEEK_END)
		t.Errorf("the size after fallocate = %d, want 1000", size)
	}
	if e := r.call(p, 285, fd, 1, 0, 5000); e != 0 { // FALLOC_FL_KEEP_SIZE
		t.Errorf("fallocate KEEP_SIZE = %d", e)
	}
	if size := r.call(p, 8, fd, 0, 2); size != 1000 {
		t.Errorf("KEEP_SIZE changed the size to %d", size)
	}
	if e := r.call(p, 285, fd, 2|1, 0, 10); e != -int64(syscall.EOPNOTSUPP) { // a hole
		t.Errorf("fallocate PUNCH_HOLE = %d, want EOPNOTSUPP", e)
	}
	if e := r.call(p, 285, fd, 0, 0, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("fallocate of 0 bytes = %d, want EINVAL", e)
	}
	r.call(p, 22, scratch+3000) // pipe
	w := uint64(le.Uint32(read(p, scratch+3004, 4)))
	if e := r.call(p, 285, w, 0, 0, 10); e != -int64(syscall.ESPIPE) {
		t.Errorf("fallocate of a pipe = %d, want ESPIPE", e)
	}
}

func TestSchedCalls(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	for _, c := range []struct {
		nr, policy uint64
		want       int64
	}{
		{146, 1, 99}, {147, 1, 1}, {146, 0, 0}, {147, 2, 1}, {146, 7, -int64(syscall.EINVAL)},
	} {
		if got := r.call(p, c.nr, c.policy); got != c.want {
			t.Errorf("sched_get_priority_%d(%d) = %d, want %d", c.nr, c.policy, got, c.want)
		}
	}
	if e := r.call(p, 204, 99999, 8, scratch); e != -int64(syscall.ESRCH) {
		t.Errorf("sched_getaffinity of no such pid = %d, want ESRCH", e)
	}
	if e := r.call(p, 204, ^uint64(0), 8, scratch); e != -int64(syscall.ESRCH) {
		t.Errorf("sched_getaffinity(-1) = %d, want ESRCH (EINVAL makes CPython grow its set for ever)", e)
	}
	r.call(p, 22, scratch+3000)
	if e := r.call(p, 424, uint64(le.Uint32(read(p, scratch+3000, 4))), 9, 0, 0); e != -int64(syscall.EBADF) {
		t.Errorf("pidfd_send_signal on a pipe = %d, want EBADF", e)
	}
}

func TestFstatOfANamedPipe(t *testing.T) {
	r, root := permRig(t)
	path := r.str(root, scratch, "/tmp/fifo")
	if e := r.call(root, nrMknod, path, syscall.S_IFIFO|0o666, 0); e != 0 {
		t.Fatalf("mknod = %d", e)
	}
	fd := r.call(root, nrOpen, path, 0o4000, 0) // O_NONBLOCK: no writer needed
	if fd < 0 {
		t.Fatalf("open = %d", fd)
	}
	r.call(root, nrStat, path, scratch+256)
	r.call(root, 5, uint64(fd), scratch+512) // fstat
	if a, b := read(root, scratch+256, 16), read(root, scratch+512, 16); string(a) != string(b) {
		t.Errorf("fstat's dev and inode %x differ from stat's %x", b, a)
	}
}

func TestLimitsAreKept(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const fsize = 1
	lim := make([]byte, 16)
	le.PutUint64(lim, 1<<31-5)
	le.PutUint64(lim[8:], ^uint64(0))
	r.put(p, scratch, lim)
	if e := r.call(p, 160, fsize, scratch); e != 0 { // setrlimit(RLIMIT_FSIZE)
		t.Fatalf("setrlimit = %d", e)
	}
	if e := r.call(p, 97, fsize, scratch+64); e != 0 || le.Uint64(read(p, scratch+64, 8)) != 1<<31-5 {
		t.Errorf("getrlimit(RLIMIT_FSIZE) = %d, soft %d", e, le.Uint64(read(p, scratch+64, 8)))
	}
	le.PutUint64(lim, 10)
	le.PutUint64(lim[8:], 5)
	r.put(p, scratch, lim)
	if e := r.call(p, 160, fsize, scratch); e != -int64(syscall.EINVAL) {
		t.Errorf("soft above hard = %d, want EINVAL", e)
	}
	if e := r.call(p, 302, ^uint64(0), 9, 0, scratch+64); e != -int64(syscall.ESRCH) { // prlimit(-1, RLIMIT_AS)
		t.Errorf("prlimit(-1) = %d, want ESRCH", e)
	}
	if e := r.call(p, 302, 99999, 9, 0, scratch+64); e != -int64(syscall.ESRCH) {
		t.Errorf("prlimit of no such pid = %d, want ESRCH", e)
	}
	r.call(p, 302, 0, 9, 0, scratch+64) // RLIMIT_AS, then set to itself
	if e := r.call(p, 302, 0, 9, scratch+64, 0); e != 0 {
		t.Errorf("prlimit setting RLIMIT_AS to what it is = %d", e)
	}
}

// W46-S02: RLIMIT_NPROC starts at Linux's threads-max / 2, so bash's
// builtins11 cannot raise it to 2^31-1 as a user.
func TestNprocStartsFiniteAndUsersCannotRaiseIt(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const nproc = 6
	if e := r.call(p, 97, nproc, scratch); e != 0 || le.Uint64(read(p, scratch, 8)) != 2048 || le.Uint64(read(p, scratch+8, 8)) != 2048 {
		t.Fatalf("getrlimit(RLIMIT_NPROC) = %d, %x", e, read(p, scratch, 16))
	}
	if e := r.call(p, 105, 1000); e != 0 { // setuid
		t.Fatalf("setuid = %d", e)
	}
	lim := make([]byte, 16)
	le.PutUint64(lim, 1<<31-1)
	le.PutUint64(lim[8:], 1<<31-1)
	r.put(p, scratch, lim)
	if e := r.call(p, 160, nproc, scratch); e != -int64(syscall.EPERM) {
		t.Errorf("a user raising RLIMIT_NPROC = %d, want EPERM", e)
	}
}

// BUG-0180: F_DUPFD from at or past RLIMIT_NOFILE is EINVAL, as Linux's
// f_dupfd (bash's vredir6); a full table below it is EMFILE.
func TestDupfdPastLimitIsEinvalBUG0180(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	lim := make([]byte, 16)
	le.PutUint64(lim, 6)
	le.PutUint64(lim[8:], 6)
	r.put(p, scratch, lim)
	if e := r.call(p, 160, 7, scratch); e != 0 { // setrlimit(RLIMIT_NOFILE, 6)
		t.Fatalf("setrlimit = %d", e)
	}
	for _, from := range []uint64{6, 10, ^uint64(0)} {
		if e := r.call(p, 72, 0, 0, from); e != -int64(syscall.EINVAL) { // fcntl(0, F_DUPFD, from)
			t.Errorf("F_DUPFD from %d = %d, want EINVAL", int64(from), e)
		}
	}
	if e := r.call(p, 72, 0, 0, 3); e != 3 {
		t.Errorf("F_DUPFD from 3 = %d, want 3", e)
	}
}

func TestPidfdSendSignalThroughProcDirectory(t *testing.T) {
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	p := r.spawn()
	fd := r.call(p, nrOpen, r.str(p, scratch, "/proc/"+strconv.Itoa(p.PID)), 0o200000, 0) // O_DIRECTORY
	if fd < 0 {
		t.Fatalf("open /proc/<pid> = %d", fd)
	}
	if e := r.call(p, 424, uint64(fd), 0, 0, 0); e != 0 { // signal 0: may it be signalled
		t.Errorf("pidfd_send_signal on /proc/<pid> = %d, want 0", e)
	}
}
