package proc_test

// pidfdsig_test.go - W29-S03: pidfd_send_signal signals the pidfd's
// process (ESRCH once it is gone; flags EINVAL), and msync checks its
// arguments and the range as Linux does.

import (
	"syscall"
	"testing"
	"time"
)

func TestPidfdSendSignal(t *testing.T) {
	r := newRig(t)
	p, child := r.spawn(), r.spawn()
	fd := r.call(p, 434, uint64(child.PID), 0) // pidfd_open
	if fd < 0 {
		t.Fatalf("pidfd_open = %d", fd)
	}
	if e := r.call(p, 424, uint64(fd), 9, 0, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("pidfd_send_signal with flags = %d, want EINVAL", e)
	}
	if e := r.call(p, 424, uint64(fd), 9, 0, 0); e != 0 { // SIGKILL
		t.Fatalf("pidfd_send_signal = %d", e)
	}
	if st, why := wait(t, child); st != 128+9 {
		t.Errorf("the child ended with %d (%s), want SIGKILL", st, why)
	}
	// ended, it still counts until init has waited for it (BUG-0319)
	e := r.call(p, 424, uint64(fd), 0, 0, 0)
	for end := time.Now().Add(5 * time.Second); e == 0 && time.Now().Before(end); e = r.call(p, 424, uint64(fd), 0, 0, 0) {
		time.Sleep(time.Millisecond)
	}
	if e != -int64(syscall.ESRCH) {
		t.Errorf("pidfd_send_signal to a process that was waited for = %d, want ESRCH", e)
	}
}

func TestMsync(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	va := uint64(r.call(p, 9, 0, 8192, 3, 0x22, ^uint64(0), 0)) // mmap two pages
	if e := r.call(p, 26, va, 8192, 4); e != 0 {                // MS_SYNC
		t.Errorf("msync of a mapping = %d", e)
	}
	for _, c := range []struct {
		addr, n, flags uint64
		want           syscall.Errno
	}{
		{va + 1, 4096, 4, syscall.EINVAL}, // not page-aligned
		{va, 4096, 5, syscall.EINVAL},     // MS_ASYNC with MS_SYNC
		{va, 4096, 8, syscall.EINVAL},     // an unknown flag
		{va + 8192, 4096, 4, syscall.ENOMEM},
	} {
		if e := r.call(p, 26, c.addr, c.n, c.flags); e != -int64(c.want) {
			t.Errorf("msync(%#x, %d, %d) = %d, want %v", c.addr, c.n, c.flags, e, c.want)
		}
	}
}
