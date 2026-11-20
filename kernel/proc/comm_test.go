package proc_test

// comm_test.go - W29-S03: writing /proc/<pid>/task/<tid>/comm names a
// thread (musl's pthread_setname_np), cut to 15 bytes without its newline;
// PR_GET_NAME reads it back; a thread that is not there is ENOENT.

import (
	"fmt"
	"syscall"
	"testing"
)

func TestCommWriteNamesAThread(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	path := fmt.Sprintf("/proc/%d/task/%d/comm", p.PID, p.PID)
	fd := r.call(p, 2, r.str(p, scratch, path), 1, 0) // O_WRONLY
	if fd < 0 {
		t.Fatalf("open %s for writing = %d", path, fd)
	}
	r.str(p, scratch+512, "a-very-long-thread-name\n")
	if n := r.call(p, 1, uint64(fd), scratch+512, 24); n != 24 {
		t.Errorf("write = %d", n)
	}
	if e := r.call(p, 157, 16, scratch+1024); e != 0 { // PR_GET_NAME
		t.Fatalf("PR_GET_NAME = %d", e)
	}
	if got := string(read(p, scratch+1024, 16)); got != "a-very-long-thr\x00" {
		t.Errorf("the name is %q, want its first 15 bytes", got)
	}
	gone := fmt.Sprintf("/proc/%d/task/%d/comm", p.PID, 99999)
	if e := r.call(p, 2, r.str(p, scratch, gone), 1, 0); e != -int64(syscall.ENOENT) {
		t.Errorf("a thread that is not there = %d, want ENOENT", e)
	}
}
