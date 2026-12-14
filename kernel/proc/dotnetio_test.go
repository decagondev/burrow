package proc_test

// dotnetio_test.go - what dotnet/runtime's io tests found (W48-S05):
// open(O_CREAT|O_EXCL) of a directory is EEXIST (BUG-0205), a part
// longer than NAME_MAX is ENAMETOOLONG before permission (BUG-0204),
// mkdir drops set-user-id and set-group-id from its mode (BUG-0206).

import (
	"strings"
	"syscall"
	"testing"
)

func TestExclusiveCreateOfADirectoryBUG0205(t *testing.T) {
	r, _ := permRig(t)
	p := r.user(1000)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/d"), 0o755)
	const rdwr, creat, excl, cloexec = 2, 0o100, 0o200, 0o2000000
	if e := r.call(p, nrOpen, r.str(p, scratch, "/tmp/d"), rdwr|creat|excl|cloexec, 0o644); e != -int64(syscall.EEXIST) {
		t.Errorf("open(dir, O_RDWR|O_CREAT|O_EXCL) = %d, want EEXIST", e)
	}
}

func TestLongPartIsENAMETOOLONGBUG0204(t *testing.T) {
	r, _ := permRig(t)
	p := r.user(1000)
	long := strings.Repeat("s", 256)
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/"+long), 0o755); e != -int64(syscall.ENAMETOOLONG) {
		t.Errorf("mkdir of a 256-byte name in / = %d, want ENAMETOOLONG", e)
	}
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/tmp/"+strings.Repeat("s", 255)), 0o755); e != 0 {
		t.Errorf("mkdir of a 255-byte name = %d, want 0", e)
	}
}

func TestMkdirDropsSetIDBitsBUG0206(t *testing.T) {
	r, _ := permRig(t)
	p := r.user(1000)
	r.call(p, 95, 0) // umask
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/tmp/g"), 0o7755); e != 0 {
		t.Fatalf("mkdir = %d", e)
	}
	if mode, _, _ := r.statOf(p, "/tmp/g"); mode&0o7777 != 0o1755 {
		t.Errorf("mkdir 07755 made mode %o, want 1755 (as Linux: mode & 01777)", mode&0o7777)
	}
}
