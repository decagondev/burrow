package proc_test

import (
	"strconv"
	"testing"

	"burrow/kernel/procfs"
)

// BUG-0155: HotSpot's attach listener binds <path>.tmp, listens and renames
// it into place (attachListener_linux), and jcmd connects through
// /proc/<pid>/root/tmp/.java_pid<pid> (the JDK's VirtualMachineImpl, for
// containers). A socket belongs to its node: the renamed node keeps it, a
// hard link reaches it, the path through /proc/<pid>/root reaches it, and
// the old name is gone.
func TestBUG0155RenamedSocketKeepsItsSocket(t *testing.T) {
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	p := r.spawn()
	r.listener(p, "/tmp/.java_pid1.tmp", 4)
	if e := r.call(p, 82, r.str(p, scratch, "/tmp/.java_pid1.tmp"), r.str(p, scratch+256, "/tmp/.java_pid1")); e != 0 {
		t.Fatalf("rename = %d", e)
	}
	if _, e := r.dial(p, "/tmp/.java_pid1", 0); e != 0 {
		t.Fatalf("connect by the new name = %d, want 0", e)
	}
	path := "/proc/" + strconv.Itoa(p.PID) + "/root/tmp/.java_pid1"
	if _, e := r.dial(p, path, 0); e != 0 {
		t.Fatalf("connect %s = %d, want 0", path, e)
	}
	if e := r.call(p, 86, r.str(p, scratch, "/tmp/.java_pid1"), r.str(p, scratch+256, "/tmp/also")); e != 0 {
		t.Fatalf("link = %d", e)
	}
	if _, e := r.dial(p, "/tmp/also", 0); e != 0 {
		t.Fatalf("connect through a hard link = %d, want 0", e)
	}
	if _, e := r.dial(p, "/tmp/.java_pid1.tmp", 0); e >= 0 {
		t.Errorf("connect by the old name = %d, want an error", e)
	}
}
