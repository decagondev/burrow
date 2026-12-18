package proc_test

// bug0224_test.go - BUG-0224: a pid namespace's init that blocks every
// signal and waits in read on a signalfd (catatonit, podman's --init) dies
// of a SIGKILL sent from outside its namespace, as on Linux. The signalfd
// was no Canceller (it lacked WriteCancel), so its read could not be
// interrupted at all, and burrow-apk rm could not remove its container.

import (
	"encoding/binary"
	"testing"

	"burrow/kernel/proc"
)

func TestBUG0224SIGKILLEndsASignalfdReader(t *testing.T) {
	r, p := mountRig(t)
	if e := r.call(p, nrUnshare, newPID); e != 0 {
		t.Fatalf("unshare(CLONE_NEWPID) = %d", e)
	}
	initPID := r.call(p, nrFork)
	init := r.newestThread(p.TID())
	all := make([]byte, 8)
	binary.LittleEndian.PutUint64(all, ^uint64(0))
	r.put(p, scratch, all)
	r.callAs(init, 14, 0, scratch, 0, 8) // rt_sigprocmask(SIG_BLOCK, everything)
	fd := r.callAs(init, 289, ^uint64(0), scratch, 8, 0)
	if fd < 0 {
		t.Fatalf("signalfd4 = %d", fd)
	}
	r.nu.Inject(proc.Request{TID: init, Nr: 0, Args: [6]uint64{uint64(fd), scratch + 64, 128}}) // read: waits
	if got := r.call(p, nrKill, uint64(initPID), 9); got != 0 {
		t.Fatalf("kill(init, SIGKILL) from outside = %d", got)
	}
	if !r.gone(int(initPID)) {
		t.Error("the namespace's init outlived a SIGKILL from outside")
	}
}
