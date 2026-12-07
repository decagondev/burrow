package proc_test

import (
	"syscall"
	"testing"
)

// W45-S03: mincore says which pages of a mapping have memory: one touched
// page of three; an unaligned start is EINVAL, an unmapped range ENOMEM.
func TestMincore(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	base := uint64(r.call(p, 9, 0, 3*4096, 3, 0x22, ^uint64(0), 0)) // MAP_PRIVATE|MAP_ANONYMOUS
	if int64(base) < 0 {
		t.Fatalf("mmap = %d", int64(base))
	}
	r.str(p, base+4096+8, "touched") // the middle page only
	vec := uint64(scratch + 2048)
	r.put(p, vec, []byte{9, 9, 9})
	if e := r.call(p, 27, base, 3*4096, vec); e != 0 {
		t.Fatalf("mincore = %d", e)
	}
	if got := read(p, vec, 3); got[0] != 0 || got[1] != 1 || got[2] != 0 {
		t.Errorf("mincore vector %v, want [0 1 0]", got)
	}
	if e := r.call(p, 27, base+1, 4096, vec); e != -int64(syscall.EINVAL) {
		t.Errorf("unaligned start = %d, want EINVAL", e)
	}
	r.call(p, 11, base+2*4096, 4096) // munmap the last page
	if e := r.call(p, 27, base, 3*4096, vec); e != -int64(syscall.ENOMEM) {
		t.Errorf("a range with a hole = %d, want ENOMEM", e)
	}
}
