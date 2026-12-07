package proc_test

// vfork_test.go - BUG-0162: vfork(2) was a copying fork, and musl's vfork,
// unlike its fork, takes none of its locks first, so the child of a busy
// threaded program (a JVM launching with jdk.lang.Process.launchMechanism
// =VFORK) could copy a lock another thread held and wait on it forever.
// vfork is CLONE_VM|CLONE_VFORK now: the child writes the parent's memory
// and the parent's call answers only once the child exits or execs.

import (
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestBUG0162VforkSharesAndHolds(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.put(p, scratch+0x200, []byte("XX"))
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 58}) // vfork
	kid := r.waitNewThread(p.TID())
	select {
	case v := <-r.nu.Thread(p.TID()).Replies:
		t.Fatalf("vfork answered %d before its child exited", v)
	case <-time.After(50 * time.Millisecond):
	}
	if n := r.callAs(kid, 79, scratch+0x200, 64); n != 2 { // getcwd: "/" into the child's memory
		t.Fatalf("the child's getcwd = %d", n)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 60}) // exit
	if pid := r.await(p.TID()); pid <= 0 {
		t.Fatalf("vfork = %d", pid)
	}
	if got := str(t, p.Mem(), scratch+0x200, 1); got != "/" {
		t.Errorf("the parent reads %q where its vfork child wrote", got)
	}
}
