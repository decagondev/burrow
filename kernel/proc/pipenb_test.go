package proc_test

// pipenb_test.go - BUG-0044: a write to a pipe with O_NONBLOCK writes what
// fits and returns at once (EAGAIN when nothing fits); one of at most
// PIPE_BUF bytes is whole or not at all.

import (
	"syscall"
	"testing"
)

func TestBug0044NonblockingPipeWrite(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fds := uint64(scratch)
	if e := r.call(p, 293, fds, 0o4000); e != 0 { // pipe2(O_NONBLOCK)
		t.Fatalf("pipe2 = %d", e)
	}
	rd, wr := uint64(le.Uint32(read(p, fds, 4))), uint64(le.Uint32(read(p, fds+4, 4)))
	buf := uint64(r.call(p, 9, 0, 256<<10, 3, 0x22, ^uint64(0), 0)) // mmap
	if n := r.call(p, 1, wr, buf, 128<<10); n != 64<<10 {
		t.Errorf("a 128 KiB write into an empty pipe = %d, want 64 KiB (what fits)", n)
	}
	if e := r.call(p, 1, wr, buf, 1); e != -int64(syscall.EAGAIN) {
		t.Errorf("a write into a full pipe = %d, want EAGAIN", e)
	}
	if n := r.call(p, 0, rd, buf, 1000); n != 1000 {
		t.Fatalf("read = %d", n)
	}
	if e := r.call(p, 1, wr, buf, 4096); e != -int64(syscall.EAGAIN) {
		t.Errorf("a PIPE_BUF write with 1000 bytes of room = %d, want EAGAIN (never split)", e)
	}
	if n := r.call(p, 1, wr, buf, 5000); n != 1000 {
		t.Errorf("a 5000-byte write with 1000 bytes of room = %d, want 1000", n)
	}
}
