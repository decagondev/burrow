package proc_test

// bug0234_test.go - BUG-0234: process_vm_readv takes its pid in the
// caller's pid namespace (strace in a container read every string as
// ESRCH and printed addresses). Docs: docs/living/BUGS_AND_MITIGATIONS.md.

import "testing"

func TestBUG0234ProcessVMReadvInAPidNamespace(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, 22, scratch+2000) // a pipe for init to hand back what it read
	rd, wr := uint64(le.Uint32(read(p, scratch+2000, 4))), uint64(le.Uint32(read(p, scratch+2004, 4)))
	r.str(p, scratch+3000, "words")
	iov := make([]byte, 32)
	le.PutUint64(iov, scratch+5000) // local: where init reads to
	le.PutUint64(iov[8:], 5)
	le.PutUint64(iov[16:], scratch+3000) // remote: the child's copy of "words"
	le.PutUint64(iov[24:], 5)
	r.put(p, scratch+4000, iov)
	if e := r.call(p, nrUnshare, newPID); e != 0 {
		t.Fatalf("unshare(CLONE_NEWPID) = %d", e)
	}
	r.call(p, nrFork)
	init := r.newestThread(p.TID())
	if got := r.callAs(init, nrFork); got != 2 {
		t.Fatalf("init's child = %d, want 2", got)
	}
	r.newestThread(init)
	r.str(p, scratch+3000, "wrong") // what a lookup by the global number would find, if p were 2
	if n := r.callAs(init, 310, 2, scratch+4000, 1, scratch+4016, 1, 0); n != 5 {
		t.Fatalf("process_vm_readv(2) from init = %d, want 5", n)
	}
	r.callAs(init, 1, wr, scratch+5000, 5)
	if n := r.call(p, 0, rd, scratch+6000, 5); n != 5 || string(read(p, scratch+6000, 5)) != "words" {
		t.Errorf("init read %q from its child", read(p, scratch+6000, 5))
	}
}
