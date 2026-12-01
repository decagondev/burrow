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
