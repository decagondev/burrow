// fsize_test.go - BUG-0091: RLIMIT_FSIZE on writes, as Linux applies it.
package proc_test

import (
	"syscall"
	"testing"
)

func TestFileSizeLimitBug0091(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	act := make([]byte, 32)
	le.PutUint64(act, 1) // SIG_IGN: Node ignores SIGXFSZ and wants the EFBIG
	r.put(p, scratch+0x400, act)
	if e := r.call(p, 13, 25, scratch+0x400, 0, 8); e != 0 { // rt_sigaction(SIGXFSZ)
		t.Fatalf("rt_sigaction = %d", e)
	}
	lim := make([]byte, 16)
	le.PutUint64(lim, 1024)
	le.PutUint64(lim[8:], ^uint64(0))
	r.put(p, scratch+0x500, lim)
	if e := r.call(p, 160, 1, scratch+0x500); e != 0 { // setrlimit(RLIMIT_FSIZE, 1 KiB)
		t.Fatalf("setrlimit = %d", e)
	}
	f := r.call(p, nrOpen, r.str(p, scratch, "/tmp/big"), 2|oCREAT, 0o644) // O_RDWR
	for _, c := range []struct {
		what string
		nr   uint64
		args []uint64
		want int64
	}{
		{"a write across the limit", 1, []uint64{uint64(f), scratch + 0x1000, 2000}, 1024},
		{"a write at the limit", 1, []uint64{uint64(f), scratch + 0x1000, 10}, -int64(syscall.EFBIG)},
		{"pwrite inside it", 18, []uint64{uint64(f), scratch + 0x1000, 100, 500}, 100},
		{"pwrite past it", 18, []uint64{uint64(f), scratch + 0x1000, 100, 1024}, -int64(syscall.EFBIG)},
		{"ftruncate past it", 77, []uint64{uint64(f), 2048}, -int64(syscall.EFBIG)},
		{"ftruncate to it", 77, []uint64{uint64(f), 1024}, 0},
	} {
		if got := r.call(p, c.nr, c.args...); got != c.want {
			t.Errorf("%s = %d, want %d", c.what, got, c.want)
		}
	}
	if e := r.call(p, 1, 1, scratch+0x1000, 4); e != 4 { // the console: no size, no limit
		t.Errorf("a write to stdout = %d, want 4", e)
	}
}
