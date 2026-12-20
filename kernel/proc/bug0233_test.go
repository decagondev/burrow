package proc_test

// bug0233_test.go - BUG-0233: a private mapping of a memfd holds the memfd's
// contents after its last descriptor closes (glycin maps the decoded image
// MAP_PRIVATE, closes the descriptor, then reads, and read zeros).
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0233).

import "testing"

func TestBUG0233PrivateMemfdMappingOutlivesTheDescriptor(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	const size, at = 1440000, 700000 // glycin's 800x600 RGB frame
	r.str(p, scratch+3000, "glycin-frame")
	fd := uint64(r.call(p, 319, scratch+3000, 3)) // MFD_CLOEXEC|MFD_ALLOW_SEALING
	if e := r.call(p, 77, fd, size); e != 0 {
		t.Fatalf("ftruncate = %d", e)
	}
	r.str(p, scratch+3100, "pixels")
	if n := r.call(p, 18, fd, scratch+3100, 6, at); n != 6 { // pwrite64
		t.Fatalf("pwrite = %d", n)
	}
	m := uint64(r.call(p, 9, 0, size, 1, 0x02, fd, 0)) // PROT_READ, MAP_PRIVATE
	if int64(m) < 0 {
		t.Fatalf("mmap = %d", int64(m))
	}
	r.call(p, 3, fd) // the last descriptor: only the mapping holds the memfd now
	if got := string(read(p, m+at, 6)); got != "pixels" {
		t.Errorf("the mapping reads %q after the close, want \"pixels\"", got)
	}
	if e := r.call(p, 11, m, size); e != 0 {
		t.Errorf("munmap = %d", e)
	}
}
