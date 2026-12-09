package proc_test

// coreutils_test.go - what coreutils' own tests found (W46-S04): a link's
// d_type (BUG-0183), getcwd in a removed directory (BUG-0184), link and
// symlink to "name/" (BUG-0185), EISDIR before permission at open
// (BUG-0187).

import (
	"syscall"
	"testing"
)

const nrGetdents64, nrRmdir = 217, 84

func TestDirentTypeOfALinkBUG0183(t *testing.T) {
	r, p := permRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/d"), 0o755)
	r.call(p, nrSymlink, r.str(p, scratch, "x"), r.str(p, scratch+256, "/tmp/d/l"))
	fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/d"), 0o200000) // O_DIRECTORY
	if fd < 0 {
		t.Fatalf("open = %d", fd)
	}
	n := r.call(p, nrGetdents64, uint64(fd), scratch+1024, 1024)
	b := read(p, scratch+1024, int(max(n, 0)))
	found := false
	for off := 0; off+19 < len(b); off += int(le.Uint16(b[off+16:])) {
		if string(b[off+19:off+20]) == "l" && b[off+20] == 0 {
			found = true
			if b[off+18] != 10 {
				t.Errorf("the link's d_type = %d, want DT_LNK (10)", b[off+18])
			}
		}
	}
	if !found {
		t.Errorf("getdents64 = %d listed no l", n)
	}
}

func TestGetcwdOfARemovedDirectoryBUG0184(t *testing.T) {
	r, p := permRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/gone"), 0o755)
	r.call(p, nrChdir, r.str(p, scratch, "/tmp/gone"))
	if e := r.call(p, nrRmdir, r.str(p, scratch, "/tmp/gone")); e != 0 {
		t.Fatalf("rmdir = %d", e)
	}
	if n := r.call(p, nrGetcwd, scratch+512, 64); n != -int64(syscall.ENOENT) {
		t.Errorf("getcwd in a removed directory = %d, want ENOENT", n)
	}
}

func TestLinkToANameWithASlashBUG0185(t *testing.T) {
	r, p := permRig(t)
	r.create(p, "/tmp/f", 0o644)
	if e := r.call(p, nrLink, r.str(p, scratch, "/tmp/f"), r.str(p, scratch+256, "/tmp/new/")); e != -int64(syscall.ENOENT) {
		t.Errorf("link to new/ = %d, want ENOENT", e)
	}
	if e := r.call(p, nrSymlink, r.str(p, scratch, "f"), r.str(p, scratch+256, "/tmp/sym/")); e != -int64(syscall.ENOENT) {
		t.Errorf("symlink to sym/ = %d, want ENOENT", e)
	}
	for _, name := range []string{"/tmp/new", "/tmp/sym"} {
		if e := r.call(p, nrLstat, r.str(p, scratch, name), scratch+512); e != -int64(syscall.ENOENT) {
			t.Errorf("lstat %s = %d: made anyway", name, e)
		}
	}
}

func TestOpenADirectoryForWritingIsEISDIRFirstBUG0187(t *testing.T) {
	r, _ := permRig(t)
	u := r.user(1000)
	if fd := r.call(u, nrOpen, r.str(u, scratch, "/"), oWRONLY|oCREAT, 0o644); fd != -int64(syscall.EISDIR) {
		t.Errorf("open(\"/\", O_WRONLY|O_CREAT) as a user = %d, want EISDIR (touch /)", fd)
	}
}
