package proc_test

// slash_test.go - W29-S03: open with O_CREAT of "name/" is EISDIR when
// name does not exist, and "file/" is ENOTDIR (shutil.copyfile to "dir/").

import (
	"syscall"
	"testing"
)

func TestOpenTrailingSlash(t *testing.T) {
	r, p := permRig(t)
	if e := r.call(p, nrOpen, r.str(p, scratch, "/tmp/nodir/"), oWRONLY|oCREAT, 0o644); e != -int64(syscall.EISDIR) {
		t.Errorf("O_CREAT of a missing name/ = %d, want EISDIR", e)
	}
	if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/nodir"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("it made the file anyway: stat = %d", e)
	}
	r.create(p, "/tmp/file", 0o644)
	if e := r.call(p, nrOpen, r.str(p, scratch, "/tmp/file/"), 0, 0); e != -int64(syscall.ENOTDIR) {
		t.Errorf("open of file/ = %d, want ENOTDIR", e)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/"), 0o200000, 0); fd < 0 {
		t.Errorf("open of a directory with a slash = %d", fd)
	}
}
