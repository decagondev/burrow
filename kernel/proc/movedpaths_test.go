package proc_test

// movedpaths_test.go - a directory descriptor and the cwd follow their
// directory through a rename (movedpaths.go, BUG-0202).

import "testing"

func TestDirFollowsRenameBug0202(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	const nrOpen, nrOpenat, nrMkdir, nrChdir, nrRename, nrAccess = 2, 257, 83, 80, 82, 21
	const oCreatWr, oDirectory = 0o101, 0o200000
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/tmp/shm"), 0o755); e != 0 {
		t.Fatalf("mkdir = %d", e)
	}
	dir := r.call(p, nrOpen, r.str(p, scratch, "/tmp/shm"), oDirectory)
	if dir < 0 {
		t.Fatalf("open the directory = %d", dir)
	}
	if e := r.call(p, nrChdir, r.str(p, scratch, "/tmp/shm")); e != 0 {
		t.Fatalf("chdir = %d", e)
	}
	if e := r.call(p, nrRename, r.str(p, scratch, "/tmp/shm"), r.str(p, scratch+64, "/tmp/shm-original")); e != 0 {
		t.Fatalf("rename = %d", e)
	}
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/tmp/shm"), 0o755); e != 0 {
		t.Fatalf("mkdir of the old name again = %d", e)
	}
	if fd := r.call(p, nrOpenat, uint64(dir), r.str(p, scratch, "bydir"), oCreatWr, 0o644); fd < 0 {
		t.Fatalf("openat(dir, bydir) = %d", fd)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "bycwd"), oCreatWr, 0o644); fd < 0 {
		t.Fatalf("open(bycwd) = %d", fd)
	}
	for _, c := range []struct {
		name string
		want int64
	}{{"/tmp/shm-original/bydir", 0}, {"/tmp/shm-original/bycwd", 0}, {"/tmp/shm/bydir", -2}, {"/tmp/shm/bycwd", -2}} {
		if e := r.call(p, nrAccess, r.str(p, scratch, c.name), 0); e != c.want {
			t.Errorf("access(%s) = %d, want %d", c.name, e, c.want)
		}
	}
}
