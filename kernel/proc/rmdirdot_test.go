package proc_test

// rmdirdot_test.go - rmdir of "." and ".." (rmdirdot.go, W45-S04).

import (
	"syscall"
	"testing"
)

func TestRmdirDotAndDotDot(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	const nrMkdir, nrChdir, nrRmdir, nrUnlinkat = 83, 80, 84, 263
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/tmp/d"), 0o755); e != 0 {
		t.Fatalf("mkdir = %d", e)
	}
	if e := r.call(p, nrChdir, r.str(p, scratch, "/tmp/d")); e != 0 {
		t.Fatalf("chdir = %d", e)
	}
	for _, c := range []struct {
		name string
		want syscall.Errno
	}{{".", syscall.EINVAL}, {"./", syscall.EINVAL}, {"/tmp/d/.", syscall.EINVAL}, {"..", syscall.ENOTEMPTY}, {"/tmp/d/..", syscall.ENOTEMPTY}} {
		if e := r.call(p, nrRmdir, r.str(p, scratch, c.name)); e != -int64(c.want) {
			t.Errorf("rmdir(%q) = %d, want %v", c.name, e, c.want)
		}
	}
	if e := r.call(p, nrUnlinkat, uint64(atFDCWD&0xFFFFFFFF), r.str(p, scratch, "."), 0x200); e != -int64(syscall.EINVAL) {
		t.Errorf("unlinkat(AT_FDCWD, \".\", AT_REMOVEDIR) = %d, want EINVAL", e)
	}
	if e := r.call(p, nrUnlinkat, uint64(atFDCWD&0xFFFFFFFF), r.str(p, scratch, "."), 0); e != -int64(syscall.EISDIR) {
		t.Errorf("unlinkat(AT_FDCWD, \".\", 0) = %d, want EISDIR", e)
	}
	r.call(p, nrChdir, r.str(p, scratch, "/"))
	if e := r.call(p, nrRmdir, r.str(p, scratch, "/tmp/d")); e != 0 {
		t.Errorf("rmdir of the directory by its name = %d, want 0 (still there)", e)
	}
}
