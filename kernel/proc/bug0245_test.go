package proc_test

// bug0245_test.go - BUG-0245: arch_prctl(ARCH_SET_GS) was -EINVAL, and
// Firefox's wasm2c sandboxes ("segue", which reach their memory through
// gs:) aborted with "wasm_rt_syscall_set_segue_base error: Invalid
// argument". The GS base is now in the thread's registers: ARCH_GET_GS
// reads it back, a fork child keeps it, and a kernel address is -EPERM.
// The nucleus's half is ktest bug0245_user_gs_base.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	archSetGS = 0x1001
	archGetGS = 0x1004
)

func TestBUG0245ArchSetGS(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if e := r.call(p, 158, archSetGS, 0x7100); e != 0 {
		t.Fatalf("ARCH_SET_GS = %d, want 0", e)
	}
	if got := r.nu.Snapshot(p.TID()).Regs.GSBase; got != 0x7100 {
		t.Errorf("the thread's GS base = %#x, want 0x7100", got)
	}
	r.call(p, 158, archGetGS, scratch)
	if got := le.Uint64(read(p, scratch, 8)); got != 0x7100 {
		t.Errorf("ARCH_GET_GS = %#x, want 0x7100", got)
	}
	if e := r.call(p, 158, archSetGS, proc.UserTop); e != -int64(syscall.EPERM) {
		t.Errorf("ARCH_SET_GS(kernel address) = %d, want -EPERM", e)
	}
	kid := r.call(p, nrFork)
	if kid <= 0 {
		t.Fatalf("fork = %d", kid)
	}
	if got := r.nu.Snapshot(r.newestThread(p.TID())).Regs.GSBase; got != 0x7100 {
		t.Errorf("the fork child's GS base = %#x, want 0x7100", got)
	}
}
