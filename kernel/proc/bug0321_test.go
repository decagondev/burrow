package proc_test

// bug0321_test.go - BUG-0321 (W58-S08): whose a record lock and an object
// in /dev/shm are. A lock follows its file over a rename and to its other
// names, and an object has an owner and a mode. And BUG-0322: the smaller
// answers of the file calls that were not Linux's.

import (
	"encoding/binary"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

// setlk is F_SETLK of the whole file with type typ.
func (r *rig) setlk(p *proc.Process, fd uint64, typ uint16) int64 {
	b := make([]byte, 32)
	binary.LittleEndian.PutUint16(b, typ)
	r.put(p, scratch+1024, b)
	return r.call(p, 72, fd, 6, scratch+1024)
}

func TestBUG0321RecordLocksFollowTheFile(t *testing.T) {
	r, a := permRig(t)
	b := r.spawn()
	r.create(a, "/tmp/db", 0o666)
	open := func(p *proc.Process, path string) uint64 {
		fd := r.call(p, nrOpen, r.str(p, scratch, path), 2)
		if fd < 0 {
			t.Fatalf("open %s = %d", path, fd)
		}
		return uint64(fd)
	}
	fa := open(a, "/tmp/db")
	if e := r.setlk(a, fa, 1); e != 0 {
		t.Fatalf("a write lock = %d", e)
	}
	if e := r.call(a, nrRename, r.str(a, scratch, "/tmp/db"), r.str(a, scratch+128, "/tmp/db2")); e != 0 {
		t.Fatalf("rename = %d", e)
	}
	if e := r.setlk(b, open(b, "/tmp/db2"), 1); e != -int64(syscall.EAGAIN) {
		t.Errorf("a lock on the renamed file = %d, want EAGAIN", e)
	}
	r.create(b, "/tmp/db", 0o666)
	if e := r.setlk(b, open(b, "/tmp/db"), 1); e != 0 {
		t.Errorf("a lock on a new file with the old name = %d", e)
	}
}

func TestBUG0321SharedMemoryHasAnOwner(t *testing.T) {
	r, root := permRig(t)
	u, v := r.user(1000), r.user(1001)
	open := func(p *proc.Process, flags uint64) int64 {
		return r.call(p, nrOpen, r.str(p, scratch, "/dev/shm/mine"), flags, 0o600)
	}
	if fd := open(u, 2|oCREAT); fd < 0 {
		t.Fatalf("shm_open = %d", fd)
	}
	if mode, uid, gid := r.statOf(u, "/dev/shm/mine"); mode != 0o600 || uid != 1000 || gid != 1000 {
		t.Errorf("stat says %o %d:%d, want 600 1000:1000", mode, uid, gid)
	}
	if fd := open(v, 0); fd != -int64(syscall.EACCES) {
		t.Errorf("another user's open = %d, want EACCES", fd)
	}
	if e := r.call(v, nrUnlink, r.str(v, scratch, "/dev/shm/mine")); e != -int64(syscall.EPERM) {
		t.Errorf("another user's unlink = %d, want EPERM", e)
	}
	if e := r.call(v, nrChmod, r.str(v, scratch, "/dev/shm/mine"), 0o666); e != -int64(syscall.EPERM) {
		t.Errorf("another user's chmod = %d, want EPERM", e)
	}
	if e := r.call(u, nrChmod, r.str(u, scratch, "/dev/shm/mine"), 0o644); e != 0 {
		t.Errorf("the owner's chmod = %d", e)
	}
	if fd := open(v, 0); fd < 0 {
		t.Errorf("an open for reading of a 0644 object = %d", fd)
	}
	if fd := open(v, 2); fd != -int64(syscall.EACCES) {
		t.Errorf("an open for writing of a 0644 object = %d, want EACCES", fd)
	}
	if fd := open(root, 2); fd < 0 {
		t.Errorf("root's open = %d", fd)
	}
}

func TestBUG0322FileCallAnswers(t *testing.T) {
	r, p := permRig(t)
	r.write(p, "/tmp/f", "0123456789")
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/d"), 0o755)
	r.call(p, nrSymlink, r.str(p, scratch, "d"), r.str(p, scratch+128, "/tmp/ln"))
	path := func(s string) uint64 { return r.str(p, scratch, s) }
	rw := uint64(r.call(p, nrOpen, path("/tmp/f"), 2))
	app := uint64(r.call(p, nrOpen, path("/tmp/f"), 2|0o2000)) // O_APPEND
	ep := uint64(r.call(p, 291, 0))                            // epoll_create1
	for _, c := range []struct {
		what string
		got  int64
		want syscall.Errno
	}{
		{"access with an unknown mode bit", r.call(p, nrAccess, path("/tmp/f"), 8), syscall.EINVAL},
		{"rmdir link/", r.call(p, 84, path("/tmp/ln/")), syscall.ENOTDIR},
		{"rename of .", r.call(p, nrRename, path("/tmp/d/."), r.str(p, scratch+128, "/tmp/e")), syscall.EBUSY},
		{"lseek with whence 9", r.call(p, 8, rw, 0, 9), syscall.EINVAL},
		{"SEEK_DATA past the end", r.call(p, 8, rw, 10, 3), syscall.ENXIO},
		{"sendfile to O_APPEND", r.call(p, 40, app, rw, 0, 4), syscall.EINVAL},
		{"syncfs of no descriptor", r.call(p, 306, 99), syscall.EBADF},
		{"pread of a directory", r.call(p, 17, uint64(r.call(p, nrOpen, path("/tmp/d"), 0)), scratch, 8, 0), syscall.EISDIR},
		{"unlink of a mount point", r.call(p, 84, path("/tmp")), syscall.EBUSY},
	} {
		if c.got != -int64(c.want) {
			t.Errorf("%s = %d, want %v", c.what, c.got, c.want)
		}
	}
	if n := r.call(p, 8, rw, 3, 4); n != 10 {
		t.Errorf("SEEK_HOLE = %d, want the size", n)
	}
	// two descriptors ready, room for one event: both come up in turn
	seen := map[uint32]bool{}
	for i := uint64(0); i < 2; i++ {
		efd := r.call(p, 290, 1, 0)
		r.epollCtl(p, int64(ep), 1, efd, 1, uint64(efd))
	}
	for i := 0; i < 2; i++ {
		if n := r.call(p, 232, ep, scratch+512, 1, 0); n != 1 {
			t.Fatalf("epoll_wait = %d", n)
		}
		seen[le.Uint32(read(p, scratch+516, 4))] = true
	}
	if len(seen) != 2 {
		t.Errorf("epoll_wait with room for one gave only %v", seen)
	}
}
