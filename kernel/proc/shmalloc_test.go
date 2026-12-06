package proc_test

import (
	"encoding/binary"
	"syscall"
	"testing"
)

// W45-S02: ZGC's heap. fallocate on a memfd commits its frames at once and
// grows it; a second mapping sees what the first wrote; a punched hole
// reads as zeros through both mappings and the descriptor, the rest stays;
// other modes are EOPNOTSUPP.
func TestFallocateMemfd(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	name := r.str(p, scratch, "heap")
	fd := uint64(r.call(p, 319, name, 0))
	base := r.nu.FramesInUse()
	if e := r.call(p, 285, fd, 0, 0, 3*4096); e != 0 { // commit three pages
		t.Fatalf("fallocate = %d", e)
	}
	if n := r.nu.FramesInUse() - base; n != 3 {
		t.Errorf("fallocate took %d frames, want 3 at once", n)
	}
	a := uint64(r.call(p, 9, 0, 3*4096, 3, 0x01, fd, 0)) // MAP_SHARED, twice
	b := uint64(r.call(p, 9, 0, 3*4096, 3, 0x01, fd, 0))
	if int64(a) < 0 || int64(b) < 0 {
		t.Fatalf("mmap = %d, %d", int64(a), int64(b))
	}
	r.str(p, a+4096-2, "keep-gone-keep")                // across the first and second pages
	if e := r.call(p, 285, fd, 3, 4096, 4096); e != 0 { // PUNCH_HOLE|KEEP_SIZE: the second page
		t.Fatalf("punch = %d", e)
	}
	if got := string(read(p, b+4096-2, 2)); got != "ke" {
		t.Errorf("before the hole: %q", got)
	}
	if got := read(p, b+4096, 12); string(got) != string(make([]byte, 12)) {
		t.Errorf("the hole through the other mapping reads %q, want zeros", got)
	}
	if n := r.call(p, 17, fd, scratch+256, 4, 4096); n != 4 || string(read(p, scratch+256, 4)) != "\x00\x00\x00\x00" {
		t.Errorf("pread of the hole = %d %q", n, read(p, scratch+256, 4))
	}
	if e := r.call(p, 285, fd, 2, 0, 4096); e != -int64(syscall.EOPNOTSUPP) { // a hole without KEEP_SIZE
		t.Errorf("PUNCH_HOLE alone = %d, want EOPNOTSUPP", e)
	}
	e := r.call(p, 5, fd, scratch+512) // fstat: st_size at 48
	if size := binary.LittleEndian.Uint64(read(p, scratch+512+48, 8)); e != 0 || size != 3*4096 {
		t.Errorf("size after fallocate = %d (fstat %d)", size, e)
	}
}
