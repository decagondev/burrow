package proc_test

import (
	"syscall"
	"testing"
)

// BUG-0160: a path ending in "/." names a directory. HotSpot's perf map
// test opens "nonexistent/." to create a file and wants the failure; a
// cleaned path created a file named nonexistent instead.
func TestBUG0160TrailingDotNeedsADirectory(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	if e := r.call(p, 2, r.str(p, scratch, "/tmp/nonexistent/."), 0o101, 0o644); e != -int64(syscall.ENOENT) {
		t.Errorf("open(O_CREAT) of missing/. = %d, want ENOENT", e)
	}
	if e := r.call(p, 4, r.str(p, scratch, "/tmp/nonexistent"), scratch+512); e != -int64(syscall.ENOENT) {
		t.Errorf("stat after it = %d: a file was made", e)
	}
	if fd := r.call(p, 2, r.str(p, scratch, "/tmp/plain"), 0o101, 0o644); fd < 0 {
		t.Fatalf("create /tmp/plain = %d", fd)
	}
	if e := r.call(p, 2, r.str(p, scratch, "/tmp/plain/."), 0); e != -int64(syscall.ENOTDIR) {
		t.Errorf("open of file/. = %d, want ENOTDIR", e)
	}
	if e := r.call(p, 2, r.str(p, scratch, "/tmp/plain/"), 0); e != -int64(syscall.ENOTDIR) {
		t.Errorf("open of file/ = %d, want ENOTDIR", e)
	}
	if e := r.call(p, 2, r.str(p, scratch, "/tmp/."), 0x10000); e < 0 { // O_DIRECTORY
		t.Errorf("open of dir/. = %d, want a descriptor", e)
	}
}
