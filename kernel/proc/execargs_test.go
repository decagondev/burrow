package proc_test

// execargs_test.go - BUG-0070: execve takes Linux's argument sizes (2 MiB
// of strings and pointers, 128 KiB a string), not 256 arguments. busybox's
// Kbuild runs sed with every source file on its command line.

import (
	"fmt"
	"strings"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

// execWith stages argv's strings and pointer array at scratch and runs
// execve of /bin/prog with them.
func execWith(r *rig, p *proc.Process, args []string) int64 {
	va := uint64(scratch + 64)
	ptrs := make([]byte, 8*(len(args)+1))
	for i, a := range args {
		r.put(p, va, append([]byte(a), 0))
		le.PutUint64(ptrs[8*i:], va)
		va += uint64(len(a) + 1)
	}
	r.put(p, va, ptrs)
	r.put(p, scratch, []byte("/bin/prog\x00"))
	return r.call(p, 59, scratch, va, 0)
}

func TestBug0070ExecveTakesLinuxSizedArguments(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	args := []string{"sed"}
	for i := 0; i < 3000; i++ { // ~150 KiB, as busybox's sed of */*.c
		args = append(args, fmt.Sprintf("/home/burrow/ports/busybox-1.36.1/dir/file%04d.c", i))
	}
	if e := execWith(r, p, args); e != 0 {
		t.Fatalf("execve with %d arguments = %d, want 0", len(args), e)
	}
	got := argvAfterExec(t, r, p)
	if len(got) != len(args) || got[2999] != args[2999] {
		t.Fatalf("the new program has %d arguments (last %q)", len(got), got[len(got)-1])
	}
	if e := execWith(r, p, []string{"x", strings.Repeat("a", 128<<10)}); e != -int64(syscall.E2BIG) {
		t.Errorf("a 128 KiB argument = %d, want E2BIG (MAX_ARG_STRLEN)", e)
	}
	big := []string{"x"}
	for i := 0; i < 20; i++ { // 20 x 120 KiB: past 2 MiB
		big = append(big, strings.Repeat("b", 120<<10))
	}
	if e := execWith(r, p, big); e != -int64(syscall.E2BIG) {
		t.Errorf("2.4 MiB of arguments = %d, want E2BIG", e)
	}
}
