package proc_test

// aslimit_test.go - RLIMIT_AS (W46-S04, aslimit.go): mmap and mremap past
// the soft limit are ENOMEM, brk keeps its break, and a MAP_FIXED
// mapping does not count what it replaces.

import (
	"syscall"
	"testing"
)

func TestAddressSpaceLimit(t *testing.T) {
	r, p := permRig(t)
	const nrMmap, nrMremap, nrBrk, nrSetrlimit = 9, 25, 12, 160
	lim := make([]byte, 16)
	le.PutUint64(lim, 1<<30)
	le.PutUint64(lim[8:], ^uint64(0))
	r.put(p, scratch+1024, lim)
	if e := r.call(p, nrSetrlimit, 9, scratch+1024); e != 0 {
		t.Fatalf("setrlimit(RLIMIT_AS) = %d", e)
	}
	if a := r.call(p, nrMmap, 0, 2<<30, 3, 0x22, ^uint64(0), 0); a != -int64(syscall.ENOMEM) {
		t.Errorf("mmap of 2 GiB under a 1 GiB limit = %#x, want ENOMEM", a)
	}
	a := r.call(p, nrMmap, 0, 64<<20, 3, 0x22, ^uint64(0), 0)
	if a < 0 {
		t.Fatalf("mmap of 64 MiB = %d", a)
	}
	if n := r.call(p, nrMremap, uint64(a), 64<<20, 2<<30, 0); n != -int64(syscall.ENOMEM) {
		t.Errorf("mremap to 2 GiB = %#x, want ENOMEM", n)
	}
	brk := r.call(p, nrBrk, 0)
	if got := r.call(p, nrBrk, uint64(brk)+(2<<30)); got != brk {
		t.Errorf("brk past the limit = %#x, want the old break %#x", got, brk)
	}
	if fixed := r.call(p, nrMmap, uint64(a), 64<<20, 3, 0x32, ^uint64(0), 0); fixed != a {
		t.Errorf("MAP_FIXED over the same 64 MiB = %#x: what it replaces must not count", fixed)
	}
}
