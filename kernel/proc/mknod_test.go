package proc_test

// mknod_test.go - mknod (W29-S03): a regular file is made with the umask
// applied and EEXIST the second time; a named pipe; a device node is
// root's (W41-S03), its number in st_rdev, and opens as ENXIO.

import (
	"syscall"
	"testing"
)

const nrMknod = 133

func TestMknod(t *testing.T) {
	r, root := permRig(t)
	path := r.str(root, scratch, "/tmp/node")
	if e := r.call(root, nrMknod, path, syscall.S_IFREG|0o666, 0); e != 0 {
		t.Fatalf("mknod S_IFREG = %d", e)
	}
	if fd := r.call(root, nrOpen, path, 0, 0); fd < 0 {
		t.Fatalf("open after mknod = %d", fd)
	}
	if e := r.call(root, nrMknod, path, syscall.S_IFREG|0o666, 0); e != -int64(syscall.EEXIST) {
		t.Errorf("mknod twice = %d, want EEXIST", e)
	}
	fifo := r.str(root, scratch, "/tmp/fifo")
	if e := r.call(root, nrMknod, fifo, syscall.S_IFIFO|0o666, 0); e != 0 { // W29-S03: a named pipe
		t.Errorf("mknod S_IFIFO = %d", e)
	}
	r.call(root, nrStat, fifo, scratch+256)
	if mode := le.Uint32(read(root, scratch+256+24, 4)); mode&syscall.S_IFMT != syscall.S_IFIFO {
		t.Errorf("the named pipe's mode %#o", mode)
	}
	dev := r.str(root, scratch, "/tmp/dev") // W41-S03: root's device node, with no driver behind it
	if e := r.call(root, nrMknod, dev, syscall.S_IFCHR|0o666, 0x0103); e != 0 {
		t.Errorf("root's mknod S_IFCHR = %d", e)
	}
	r.call(root, nrStat, dev, scratch+256)
	if mode, rdev := le.Uint32(read(root, scratch+256+24, 4)), le.Uint64(read(root, scratch+256+40, 8)); mode&syscall.S_IFMT != syscall.S_IFCHR || rdev != 0x0103 {
		t.Errorf("the device node: mode %#o rdev %#x", mode, rdev)
	}
	if fd := r.call(root, nrOpen, dev, 0, 0); fd != -int64(syscall.ENXIO) {
		t.Errorf("open of a device node outside devfs = %d, want ENXIO", fd)
	}
	u := r.user(1000)
	if e := r.call(u, nrMknod, r.str(u, scratch, "/tmp/udev"), syscall.S_IFCHR|0o666, 0x0103); e != -int64(syscall.EPERM) {
		t.Errorf("a user's mknod S_IFCHR = %d, want EPERM", e)
	}
}

// TestFifo: a named pipe opens as a pipe's ends: a non-blocking reader at
// once, a writer then too, and bytes flow; a non-blocking writer with no
// reader is ENXIO; O_RDWR reads what it wrote; the node outlives its ends.
func TestFifo(t *testing.T) {
	r, p := permRig(t)
	path := r.str(p, scratch+2048, "/tmp/q")
	if e := r.call(p, nrMknod, path, syscall.S_IFIFO|0o600, 0); e != 0 {
		t.Fatalf("mkfifo = %d", e)
	}
	const oNONBLOCK, oRDWR = 0o4000, 2
	if e := r.call(p, nrOpen, path, oWRONLY|oNONBLOCK, 0); e != -int64(syscall.ENXIO) {
		t.Errorf("a non-blocking writer with no reader = %d, want ENXIO", e)
	}
	rd := r.call(p, nrOpen, path, oNONBLOCK, 0)
	if rd < 0 {
		t.Fatalf("a non-blocking reader = %d", rd)
	}
	wr := r.call(p, nrOpen, path, oWRONLY, 0) // a reader is there: no wait
	if wr < 0 {
		t.Fatalf("a writer = %d", wr)
	}
	r.put(p, scratch+4096, []byte("through"))
	if n := r.call(p, 1, uint64(wr), scratch+4096, 7); n != 7 {
		t.Errorf("write = %d", n)
	}
	if n := r.call(p, 0, uint64(rd), scratch+5000, 64); n != 7 || string(read(p, scratch+5000, 7)) != "through" {
		t.Errorf("read %q (%d)", read(p, scratch+5000, 7), n)
	}
	r.call(p, nrClose, uint64(wr))
	r.call(p, nrClose, uint64(rd))
	rw := r.call(p, nrOpen, path, oRDWR, 0)
	if rw < 0 {
		t.Fatalf("O_RDWR = %d", rw)
	}
	if n := r.call(p, 1, uint64(rw), scratch+4096, 3); n != 3 || r.call(p, 0, uint64(rw), scratch+5000, 64) != 3 {
		t.Error("O_RDWR does not read what it wrote")
	}
	r.call(p, nrClose, uint64(rw))
	if e := r.call(p, nrUnlink, path); e != 0 {
		t.Errorf("unlink of the named pipe = %d", e)
	}
}
