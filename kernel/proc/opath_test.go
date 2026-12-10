package proc_test

// opath_test.go - W41-S05: O_PATH names a socket node, which a plain open
// refuses with ENXIO; reading it is EBADF and fstat sees the socket.

import (
	"syscall"
	"testing"
)

const (
	oPathFlag = 0x200000
	atCWD     = ^uint64(99) // AT_FDCWD
)

func TestOPathOnASocketNode(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.listener(p, "/tmp/attach", 1)
	name := r.str(p, scratch, "/tmp/attach")
	if e := r.call(p, 257, atCWD, name, 0); e != -int64(syscall.ENXIO) {
		t.Errorf("a plain open of a socket = %d, want ENXIO", e)
	}
	fd := r.call(p, 257, atCWD, name, oPathFlag|0x80000)
	if fd < 0 {
		t.Fatalf("open(O_PATH) = %d", fd)
	}
	if e := r.call(p, 0, uint64(fd), scratch+100, 1); e != -int64(syscall.EBADF) {
		t.Errorf("read of an O_PATH descriptor = %d, want EBADF", e)
	}
	if e := r.call(p, 5, uint64(fd), scratch+200); e != 0 || le.Uint32(read(p, scratch+224, 4))&0o170000 != 0o140000 {
		t.Errorf("fstat = %d, mode %o", e, le.Uint32(read(p, scratch+224, 4)))
	}
	if e := r.call(p, 257, atCWD, name, oPathFlag|0x10000); e != -int64(syscall.ENOTDIR) {
		t.Errorf("O_PATH|O_DIRECTORY of a socket = %d, want ENOTDIR", e)
	}
}

// BUG-0195: readlinkat(fd, "") reads the link an O_PATH|O_NOFOLLOW
// descriptor names (diffutils' --no-dereference); any other descriptor
// with an empty name is ENOENT, a closed one EBADF.
func TestReadlinkatEmptyNameOfAnOPathLinkBUG0195(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	if e := r.call(p, nrSymlink, r.str(p, scratch, "../target"), r.str(p, scratch+256, "/tmp/l")); e != 0 {
		t.Fatalf("symlink = %d", e)
	}
	fd := r.call(p, 257, atCWD, r.str(p, scratch, "/tmp/l"), oPathFlag|0x20000) // O_NOFOLLOW
	if fd < 0 {
		t.Fatalf("open(O_PATH|O_NOFOLLOW) = %d", fd)
	}
	empty := r.str(p, scratch+512, "")
	if n := r.call(p, 267, uint64(fd), empty, scratch+600, 64); n != 9 || string(read(p, scratch+600, 9)) != "../target" {
		t.Errorf("readlinkat(fd, \"\") = %d %q, want ../target", n, read(p, scratch+600, 9))
	}
	dir := r.call(p, 257, atCWD, r.str(p, scratch, "/tmp"), 0x10000) // O_DIRECTORY
	if e := r.call(p, 267, uint64(dir), empty, scratch+600, 64); e != -int64(syscall.ENOENT) {
		t.Errorf("readlinkat(a directory, \"\") = %d, want ENOENT", e)
	}
	if e := r.call(p, 267, 77, empty, scratch+600, 64); e != -int64(syscall.EBADF) {
		t.Errorf("readlinkat(a closed fd, \"\") = %d, want EBADF", e)
	}
}
