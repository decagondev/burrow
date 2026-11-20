package proc_test

// stack_test.go - BUG-0043: the main thread's stack is Linux's 8 MiB,
// as getrlimit says, and demand-zero: its bottom page can be written, and
// a new process holds frames only for the pages its start-up touched.

import (
	"testing"

	"burrow/kernel/proc"
)

func TestBug0043StackIsEightMiBDemandZero(t *testing.T) {
	r := newRig(t)
	before := r.nu.FramesInUse()
	p := r.spawn()
	if used := r.nu.FramesInUse() - before; used > 64 {
		t.Errorf("a new process holds %d frames; the stack is not demand-zero", used)
	}
	if proc.StackSize != 8<<20 {
		t.Errorf("StackSize = %d, want 8 MiB", proc.StackSize)
	}
	buf := uint64(scratch + 4096)
	if e := r.call(p, 97, 3, buf); e != 0 { // getrlimit(RLIMIT_STACK)
		t.Fatalf("getrlimit = %d", e)
	}
	if soft := le.Uint64(read(p, buf, 8)); soft != 8<<20 {
		t.Errorf("RLIMIT_STACK = %d, want 8 MiB", soft)
	}
	r.put(p, proc.StackTop-proc.StackSize, []byte("bottom")) // the deepest page
	if got := string(read(p, proc.StackTop-proc.StackSize, 6)); got != "bottom" {
		t.Errorf("the stack's bottom page reads %q", got)
	}
}
