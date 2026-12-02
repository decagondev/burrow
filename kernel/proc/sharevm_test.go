package proc_test

// sharevm_test.go - W41-S09: clone's process shape with CLONE_VM,
// CLONE_FILES and CLONE_VFORK, as pasta uses it: the child's write to
// memory and the descriptor it opens are its parent's too, and the
// parent's clone answers only when the child exits; the parent's memory
// and table outlive the child. A plain fork still copies both.

import (
	"testing"
	"time"

	"burrow/kernel/proc"
)

// waitNewThread is the thread a call of before's process started, once
// the dispatcher has made it.
func (r *rig) waitNewThread(before uint64) uint64 {
	r.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for tid := before + 1; tid < before+100; tid++ {
			if r.nu.Thread(tid) != nil {
				return tid
			}
		}
		time.Sleep(time.Millisecond)
	}
	r.t.Fatal("no new thread")
	return 0
}

func TestCloneVMSharesMemoryAndFiles(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const stack = scratch + 0x800
	const flags = 0x100 | 0x400 | 0x4000 | 17 // CLONE_VM|CLONE_FILES|CLONE_VFORK|SIGCHLD
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 56, Args: [6]uint64{flags, stack}})
	kid := r.waitNewThread(p.TID())
	select {
	case v := <-r.nu.Thread(p.TID()).Replies:
		t.Fatalf("the vfork parent's clone answered %d before its child exited", v)
	case <-time.After(50 * time.Millisecond):
	}
	// the child writes into memory and opens a descriptor
	path := r.str(p, scratch+0x100, "/bin/prog")
	r.put(p, scratch+0x200, []byte("from the child"))
	fd := r.callAs(kid, 257, uint64(0xFFFFFF9C), path, 0, 0) // openat(AT_FDCWD, "/bin/prog", O_RDONLY)
	if fd < 0 {
		t.Fatalf("child's openat = %d", fd)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231}) // exit_group
	if pid := r.await(p.TID()); pid <= 0 {
		t.Fatalf("clone = %d", pid)
	}
	if got := str(t, p.Mem(), scratch+0x200, 14); got != "from the child" {
		t.Errorf("parent reads %q where the child wrote", got)
	}
	if n := r.call(p, 3, uint64(fd)); n != 0 { // close: the child's descriptor is the parent's
		t.Errorf("parent's close of the child's fd %d = %d, want 0", fd, n)
	}
	r.put(p, scratch+0x300, []byte("still mine")) // the child's exit left the parent's memory
	if got := str(t, p.Mem(), scratch+0x300, 10); got != "still mine" {
		t.Errorf("parent's memory after the child exited: %q", got)
	}
	// a plain fork copies: the child's descriptor is not the parent's
	pid := r.call(p, 57)
	if pid <= 0 {
		t.Fatalf("fork = %d", pid)
	}
	child := r.newestThread(kid)
	fd = r.callAs(child, 257, uint64(0xFFFFFF9C), path, 0, 0)
	if n := r.call(p, 3, uint64(fd)); n >= 0 {
		t.Errorf("parent's close of a fork child's fd %d = %d, want EBADF", fd, n)
	}
}
