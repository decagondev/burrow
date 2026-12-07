package proc_test

import (
	"testing"

	"burrow/kernel/proc"
)

// BUG-0159: a shared mapping's page past the end of its object after a
// truncate faults with SIGBUS (OpenJDK's InternalErrorTest maps a file,
// rewrites it shorter and reads on): the page touched before the cut is
// taken away, and touching it again is FaultBus; the first page reads on.
func TestBUG0159TruncateTakesMappedPagesAway(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 319, r.str(p, scratch, "cut"), 0)) // memfd_create
	if e := r.call(p, 77, fd, 2*4096); e != 0 {               // ftruncate: two pages
		t.Fatalf("ftruncate = %d", e)
	}
	base := uint64(r.call(p, 9, 0, 2*4096, 3, 0x01, fd, 0)) // MAP_SHARED
	r.str(p, base+8, "first")
	r.str(p, base+4096+8, "second") // both pages have frames now
	if e := r.call(p, 77, fd, 1); e != 0 {
		t.Fatalf("ftruncate to 1 byte = %d", e)
	}
	if got := p.Mem().FaultIn(base+4096+8, false); got != proc.FaultBus {
		t.Errorf("a fault on the page past the end = %v, want FaultBus (SIGBUS)", got)
	}
	if got := string(read(p, base, 1)); got != "\x00" {
		t.Errorf("the first byte reads %q, want the truncate's zero", got)
	}
	if e := r.call(p, 77, fd, 2*4096); e != 0 { // grown again: the page is there, zero
		t.Fatalf("ftruncate up = %d", e)
	}
	if got := p.Mem().FaultIn(base+4096+8, false); got != proc.FaultResume {
		t.Errorf("after growing again: %v, want FaultResume", got)
	}
}
