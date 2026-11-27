package proc_test

// ptracedr_test.go - W35-S06: hardware breakpoints through PEEKUSER and
// POKEUSER of u_debugreg, as gdb sets a watchpoint: DR0 an address, DR7 a
// 4-byte write watch; Linux's refusals (DR4, a kernel address, a misaligned
// watch, a long execute breakpoint); the nucleus gets DR0-DR3 and DR7; a
// #DB whose DR6 says B0 is SIGTRAP with TRAP_HWBKPT and DR6 reads B0; a
// detach disarms.

import (
	"testing"

	"burrow/kernel/proc"
)

const (
	userDR     = 848 // offsetof(struct user, u_debugreg)
	dr7Watch4  = 0x1 | 0x1<<16 | 0x3<<18
	trapHwbkpt = 4
)

func TestPtraceHardwareWatchpoint(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child, kid := r.tracedStopped(p)
	pid := uint64(child)
	poke := func(i int, v uint64) int64 { return r.pt(p, ptPokeUser, pid, uint64(userDR+8*i), v) }
	for _, c := range []struct {
		i    int
		v    uint64
		want int64
		why  string
	}{
		{4, 0, -5, "DR4"},
		{0, 0xFFFFFFFF80100000, -5, "a kernel address"},
		{0, scratch + 2, 0, "an address"},
		{7, dr7Watch4, -22, "a 4-byte watch on an address 2 past a multiple of 4"},
		{0, scratch + 8, 0, "an aligned address"},
		{7, 0x1 | 0x3<<18, -22, "an execute breakpoint 4 bytes long"},
		{7, dr7Watch4, 0, "a 4-byte write watch"},
	} {
		if e := poke(c.i, c.v); e != c.want {
			t.Errorf("POKEUSER DR%d %#x (%s) = %d, want %d", c.i, c.v, c.why, e, c.want)
		}
	}
	if got := r.nu.Thread(kid).DebugRegs; got != [proc.DebugRegCount]uint64{scratch + 8, 0, 0, 0, dr7Watch4} {
		t.Fatalf("the nucleus holds %#x", got)
	}
	r.pt(p, ptCont, pid, 0, 0)
	r.idle(kid)
	rip := r.nu.Thread(kid).Regs.RIP
	r.nu.Inject(proc.Request{TID: kid, Nr: 0xFFFF0001, Args: [6]uint64{0xFFFF0FF1, rip}}) // #DB, DR6 B0
	if _, st := r.waitTrace(p, int(child), 0); st != sigTRAP<<8|0x7F {
		t.Fatalf("after the watched write: status %#x, want SIGTRAP", st)
	}
	r.pt(p, ptGetSiginfo, pid, 0, regsVA)
	if si := read(p, regsVA, 24); le.Uint32(si[8:]) != trapHwbkpt || le.Uint64(si[16:]) != rip {
		t.Errorf("siginfo code %d addr %#x, want TRAP_HWBKPT at %#x", le.Uint32(si[8:]), le.Uint64(si[16:]), rip)
	}
	if e := r.pt(p, ptPeekUser, pid, userDR+6*8, regsVA+64); e != 0 || le.Uint64(read(p, regsVA+64, 8)) != 1 {
		t.Errorf("PEEKUSER DR6 = %d, %#x, want B0", e, le.Uint64(read(p, regsVA+64, 8)))
	}
	r.pt(p, ptDetach, pid, 0, 0)
	if got := r.nu.Thread(kid).DebugRegs; got != [proc.DebugRegCount]uint64{} {
		t.Errorf("after DETACH the nucleus holds %#x", got)
	}
	r.sys.Kill(child, sigKILL)
}
