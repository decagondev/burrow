package proc_test

// bug0266_test.go - BUG-0266: Thunderbird's child processes all crashed in
// podman's container. Mozilla makes a memfd's read-only copy by opening
// /proc/self/fd/N; in a pid namespace that was EACCES (the pid of the name
// was taken for a global one when asking who may trace it), so the parent
// fell back to /dev/shm and its children, which use memfds, refused memory
// without seals. The copy must also really be read-only, as Linux's is: a
// description of its own.

import (
	"io/fs"
	"strconv"
	"syscall"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/procfs"
)

func TestBUG0266MemfdReopenedInAPidNamespace(t *testing.T) {
	r, p := mountRig(t)
	r.sys.AddFSType("proc", func(_, _ string, q *proc.Process) (fs.FS, error) {
		return procfs.New(q.ProcSource(), procfs.Static{CPUs: 1}), nil
	})
	if e := r.call(p, nrUnshare, newPID); e != 0 {
		t.Fatalf("unshare(CLONE_NEWPID) = %d", e)
	}
	fd := r.call(p, 319, r.str(p, scratch, "mozilla-ipc"), 3)
	r.str(p, scratch+512, "proc")
	r.str(p, scratch+1024, "/tmp")
	r.str(p, scratch+1536, "/tmp/self/fd/"+strconv.Itoa(int(fd)))
	r.str(p, scratch+2048, "/tmp/self/ns/uts")
	r.call(p, nrFork)
	init := r.newestThread(p.TID())
	if e := r.callAs(init, nrMount, scratch+512, scratch+1024, scratch+512, 0, 0); e != 0 {
		t.Fatalf("mount proc = %d", e)
	}
	if got := r.callAs(init, 2, scratch+1536, 0); got < 0 {
		t.Errorf("a memfd's /proc/self/fd/N in the namespace = %d, want a descriptor", got)
	}
	r.callAs(init, nrFork) // pid 2 there: its number is another process's outside
	kid := r.newestThread(init)
	if e := r.callAs(kid, 105, 1000); e != 0 { // setuid: root may trace any process, right or wrong
		t.Fatalf("setuid = %d", e)
	}
	if got := r.callAs(kid, 2, scratch+1536, 0); got < 0 {
		t.Errorf("the same by the namespace's second process = %d", got)
	}
	if got := r.callAs(kid, 2, scratch+2048, 0); got < 0 {
		t.Errorf("/proc/self/ns/uts there = %d", got)
	}
}

func TestBUG0266MemfdReadOnlyCopy(t *testing.T) {
	const eacces, ebadf, eperm = -int64(syscall.EACCES), -int64(syscall.EBADF), -int64(syscall.EPERM)
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	p := r.spawn()
	check := func(what string, got, want int64) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %d, want %d", what, got, want)
		}
	}
	fd := uint64(r.call(p, 319, r.str(p, scratch, "mozilla-ipc"), 3))
	link := r.str(p, scratch+512, "/proc/self/fd/"+strconv.Itoa(int(fd)))
	ro := uint64(r.call(p, 2, link, 0)) // before the size is set, as Mozilla does
	check("ftruncate", r.call(p, 77, fd, 8192), 0)
	check("write of 6", r.call(p, 1, fd, r.str(p, scratch, "pixels"), 6), 6)
	check("the copy's own position: read", r.call(p, 0, ro, scratch+256, 6), 6)
	if got := string(read(p, scratch+256, 6)); got != "pixels" {
		t.Errorf("the copy reads %q", got)
	}
	check("F_ADD_SEALS", r.call(p, 72, fd, 1033, 6), 0)
	check("F_GET_SEALS of the copy", r.call(p, 72, ro, 1034), 6)
	check("write to the copy", r.call(p, 1, ro, scratch, 6), ebadf)
	check("F_ADD_SEALS on the copy", r.call(p, 72, ro, 1033, 1), eperm)
	check("a writable MAP_SHARED of the copy", r.call(p, 9, 0, 8192, 3, 0x01, ro, 0), eacces)
	m := r.call(p, 9, 0, 8192, 1, 0x01, ro, 0)
	if m < 0 {
		t.Fatalf("a read-only MAP_SHARED of the copy = %d", m)
	}
	check("mprotect of it to write", r.call(p, 10, uint64(m), 8192, 3), eacces)
	check("O_TRUNC against F_SEAL_SHRINK", r.call(p, 2, link, 0x201), eperm)
	if rw := r.call(p, 2, link, 2); rw < 0 || r.call(p, 9, 0, 8192, 3, 0x01, uint64(rw), 0) < 0 {
		t.Errorf("reopened for writing = %d, or it does not map writable", rw)
	}
}
