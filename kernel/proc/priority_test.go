package proc_test

// priority_test.go - W29-S03: getpriority/setpriority keep a nice value
// with Linux's rules, and F_GETPIPE_SZ/F_SETPIPE_SZ a pipe's capacity.

import (
	"syscall"
	"testing"
)

func TestPriority(t *testing.T) {
	r, root := permRig(t)
	if v := r.call(root, 140, 0, 0); v != 20 { // getpriority(PRIO_PROCESS, self): 20 - nice
		t.Errorf("getpriority of a new process = %d, want 20", v)
	}
	u := r.user(1000)
	if e := r.call(u, 141, 0, 0, 5); e != 0 {
		t.Fatalf("setpriority(5) = %d", e)
	}
	if v := r.call(u, 140, 0, 0); v != 15 {
		t.Errorf("getpriority after nice 5 = %d, want 15", v)
	}
	if e := r.call(u, 141, 0, 0, 0); e != -int64(syscall.EACCES) {
		t.Errorf("a user lowering its nice value = %d, want EACCES", e)
	}
	if e := r.call(u, 141, 0, uint64(root.PID), 10); e != -int64(syscall.EPERM) {
		t.Errorf("a user renicing root's process = %d, want EPERM", e)
	}
	if e := r.call(root, 141, 0, uint64(u.PID), ^uint64(4)); e != 0 || r.call(u, 140, 0, 0) != 25 {
		t.Errorf("root renicing to -5 (^4) = %d", e)
	}
	if e := r.call(root, 140, 0, 99999); e != -int64(syscall.ESRCH) {
		t.Errorf("getpriority of no process = %d, want ESRCH", e)
	}
	if e := r.call(root, 140, 7, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("getpriority with a bad which = %d, want EINVAL", e)
	}
}

func TestPipeSize(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if r.call(p, 22, scratch) != 0 { // pipe
		t.Fatal("pipe")
	}
	w := uint64(le.Uint32(read(p, scratch+4, 4)))
	if v := r.call(p, 72, w, 1032); v != 64<<10 { // F_GETPIPE_SZ
		t.Errorf("F_GETPIPE_SZ = %d, want 64 KiB", v)
	}
	if v := r.call(p, 72, w, 1031, 5000); v != 8192 { // F_SETPIPE_SZ: a power of two of pages
		t.Errorf("F_SETPIPE_SZ(5000) = %d, want 8192", v)
	}
	if v := r.call(p, 72, w, 1032); v != 8192 {
		t.Errorf("F_GETPIPE_SZ after the change = %d", v)
	}
	buf := uint64(r.call(p, 9, 0, 1<<16, 3, 0x22, ^uint64(0), 0))
	r.call(p, 72, w, 4, 0o4000) // F_SETFL O_NONBLOCK
	if n := r.call(p, 1, w, buf, 1<<16); n != 8192 {
		t.Errorf("a non-blocking 64 KiB write into an 8 KiB pipe = %d", n)
	}
	if e := r.call(p, 72, w, 1031, 4096); e != -int64(syscall.EBUSY) {
		t.Errorf("shrinking below what it holds = %d, want EBUSY", e)
	}
	if e := r.call(p, 72, 0, 1032); e != -int64(syscall.EBADF) {
		t.Errorf("F_GETPIPE_SZ of a terminal = %d, want EBADF", e)
	}
}
