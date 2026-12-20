package proc_test

// bug0229_test.go - BUG-0229: a directory descriptor opened before
// pivot_root and a detaching umount2 of the old root reached nothing
// afterwards (Burrow kept its place as a path that no longer named it), so
// bubblewrap's openat(proc_fd, "self") failed after its pivots: "open
// /proc/self failed", in every GTK program's image loader in Alpine
// (W52-S04). Linux's descriptor keeps the mount; Burrow's path now follows
// the tree (kernel/proc/pivotpaths.go, kernel/vfs/detach.go).

import (
	"testing"
)

func TestBUG0229DescriptorOutlivesPivotAndDetach(t *testing.T) {
	r, a := mountRig(t)
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new"), 0o755)
	if e := r.call(a, nrUnshare, newNS); e != 0 {
		t.Fatalf("unshare(CLONE_NEWNS) = %d", e)
	}
	// bwrap: proc_fd = open("/proc", O_PATH), before anything moves
	dir := r.call(a, 257, atFDCWD, r.str(a, scratch, "/etc"), 0o10000000|0o200000) // O_PATH|O_DIRECTORY
	if dir < 0 {
		t.Fatalf("open /etc O_PATH = %d", dir)
	}
	if e := r.mount(a, "none", "/tmp/new", "tmpfs", 0); e != 0 {
		t.Fatalf("mount = %d", e)
	}
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new/oldroot"), 0o755)
	if e := r.call(a, nrPivotRoot, r.str(a, scratch, "/tmp/new"), r.str(a, scratch+256, "/tmp/new/oldroot")); e != 0 {
		t.Fatalf("pivot_root = %d", e)
	}
	if e := r.call(a, nrUmount2, r.str(a, scratch, "/oldroot"), mntDetach); e != 0 {
		t.Fatalf("umount2 /oldroot MNT_DETACH = %d", e)
	}
	// the old tree is gone from every path, but the descriptor still reaches it
	if e := r.call(a, nrStat, r.str(a, scratch, "/oldroot/etc/motd"), scratch+256); e >= 0 {
		t.Errorf("the detached root is still named by a path")
	}
	fd := r.call(a, 257, uint64(dir), r.str(a, scratch, "motd"), 0)
	if fd < 0 {
		t.Fatalf("openat(dir opened before the pivot, \"motd\") = %d, want the old root's /etc/motd", fd)
	}
	if n := r.call(a, nrRead, uint64(fd), scratch+512, 64); n != int64(len("hello file\n")) {
		t.Errorf("read through it = %d", n)
	}
}
