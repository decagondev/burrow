package proc_test

// bug0252_test.go - BUG-0252: a detaching umount2 in one mount namespace
// renamed open descriptions that processes in another namespace shared, so
// their record locks, kept by path, were never dropped: Firefox's sandboxed
// content processes detach their old root, the main process's profile
// .parentlock description was renamed into the detached tree, and its lock
// outlived it; the next Firefox found its profile in use (W52-S06).

import (
	"encoding/binary"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestBUG0252DetachLeavesOtherNamespacesPaths(t *testing.T) {
	r, a := mountRig(t)
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new"), 0o755)
	fd := r.call(a, 257, atFDCWD, r.str(a, scratch, "/etc/motd"), 0)
	if fd < 0 {
		t.Fatalf("open = %d", fd)
	}
	lk := make([]byte, 32) // F_RDLCK over the whole file, staged before the fork
	r.put(a, scratch+1024, lk)
	if pid := r.call(a, 57); pid <= 0 { // fork: the child shares the description
		t.Fatalf("fork = %d", pid)
	}
	kid := r.newestThread(a.TID())
	if e := r.callAs(kid, 72, uint64(fd), 6, scratch+1024); e != 0 { // F_SETLK, in the first namespace
		t.Fatalf("child's lock = %d", e)
	}
	// the parent goes into a namespace of its own and detaches the old root
	if e := r.call(a, nrUnshare, newNS); e != 0 {
		t.Fatalf("unshare(CLONE_NEWNS) = %d", e)
	}
	if e := r.mount(a, "none", "/tmp/new", "tmpfs", 0); e != 0 {
		t.Fatalf("mount = %d", e)
	}
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new/oldroot"), 0o755)
	if e := r.call(a, nrPivotRoot, r.str(a, scratch, "/tmp/new"), r.str(a, scratch+256, "/tmp/new/oldroot")); e != 0 {
		t.Fatalf("pivot_root = %d", e)
	}
	if e := r.call(a, nrUmount2, r.str(a, scratch, "/oldroot"), mntDetach); e != 0 {
		t.Fatalf("umount2 MNT_DETACH = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231}) // the lock's owner exits: its lock goes
	b := r.spawn()
	fb := r.call(b, 257, atFDCWD, r.str(b, scratch, "/etc/motd"), 0)
	q := make([]byte, 32)
	binary.LittleEndian.PutUint16(q, 1) // would a write lock be refused?
	for i := 0; ; i++ {
		r.put(b, scratch+1024, q)
		if e := r.call(b, 72, uint64(fb), 5, scratch+1024); e != 0 { // F_GETLK
			t.Fatalf("F_GETLK = %d", e)
		}
		got := read(b, scratch+1024, 32)
		if binary.LittleEndian.Uint16(got) == 2 { // F_UNLCK: nothing holds it
			break
		}
		if i == 100 {
			t.Fatalf("a lock of pid %d is still held after it exited", int32(binary.LittleEndian.Uint32(got[24:])))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
