package proc_test

// xfer_test.go - W29-S03: sendfile and copy_file_range copy inside the
// kernel; with an offset pointer the input's own position stays, without
// one it moves; a pipe is no input; flags and O_APPEND are refused.

import (
	"syscall"
	"testing"
)

func TestSendfileAndCopyFileRange(t *testing.T) {
	r, p := permRig(t)
	wopen := func(path string) int64 { return r.call(p, nrOpen, r.str(p, scratch, path), oWRONLY|oCREAT, 0o644) }
	src := wopen("/tmp/src")
	r.put(p, scratch+512, []byte("hello world"))
	if n := r.call(p, 1, uint64(src), scratch+512, 11); n != 11 {
		t.Fatalf("write = %d", n)
	}
	r.call(p, nrClose, uint64(src))
	in := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/src"), 0, 0))
	out := uint64(wopen("/tmp/dst"))
	if n := r.call(p, 40, out, in, 0, 5); n != 5 { // sendfile(out, in, NULL, 5)
		t.Fatalf("sendfile without an offset = %d", n)
	}
	if pos := r.call(p, 8, in, 0, 1); pos != 5 { // lseek(in, 0, SEEK_CUR)
		t.Errorf("the input's position after sendfile = %d, want 5", pos)
	}
	off := uint64(scratch + 1024)
	r.put(p, off, []byte{6, 0, 0, 0, 0, 0, 0, 0})
	if n := r.call(p, 40, out, in, off, 100); n != 5 {
		t.Errorf("sendfile from offset 6 = %d, want 5", n)
	}
	if got := le.Uint64(read(p, off, 8)); got != 11 {
		t.Errorf("the offset after sendfile = %d, want 11", got)
	}
	if pos := r.call(p, 8, in, 0, 1); pos != 5 {
		t.Errorf("sendfile with an offset moved the input's position to %d", pos)
	}
	back := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/dst"), 0, 0))
	if n := r.call(p, 0, back, scratch+2048, 64); n != 10 || string(read(p, scratch+2048, 10)) != "helloworld" {
		t.Errorf("the output reads %q (%d)", read(p, scratch+2048, 10), n)
	}
	r.put(p, off, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	if e := r.call(p, 40, out, in, off, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("sendfile from offset -1 = %d, want EINVAL", e)
	}
	r.call(p, 22, scratch+3000) // pipe
	pr := uint64(le.Uint32(read(p, scratch+3000, 4)))
	if e := r.call(p, 40, out, pr, 0, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("sendfile from a pipe = %d, want EINVAL", e)
	}
	cp := uint64(wopen("/tmp/copy"))
	r.put(p, off, make([]byte, 8))
	if n := r.call(p, 326, in, off, cp, 0, 64, 0); n != 11 {
		t.Errorf("copy_file_range = %d, want 11", n)
	}
	if e := r.call(p, 326, in, 0, cp, 0, 1, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("copy_file_range with flags = %d, want EINVAL", e)
	}
	app := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/copy"), oWRONLY|0o2000, 0)) // O_APPEND
	if e := r.call(p, 326, in, 0, app, 0, 1, 0); e != -int64(syscall.EBADF) {
		t.Errorf("copy_file_range into an O_APPEND file = %d, want EBADF", e)
	}
	again := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/copy"), 0, 0))
	if n := r.call(p, 0, again, scratch+2048, 64); n != 11 || string(read(p, scratch+2048, 11)) != "hello world" {
		t.Errorf("the copy reads %q (%d)", read(p, scratch+2048, 11), n)
	}
}
