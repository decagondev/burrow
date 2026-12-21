package proc_test

// mlock_test.go - W53-S01: mlock, mlock2, munlock, mlockall and munlockall
// as Linux answers them (gpg-agent and KeePassXC lock their secrets'
// pages): the start rounded down, holes ENOMEM, RLIMIT_MEMLOCK counted for a
// process without CAP_IPC_LOCK, locks not inherited by fork.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	nrMlock      = 149
	nrMunlock    = 150
	nrMlockall   = 151
	nrMunlockall = 152
	nrMlock2     = 325
)

func TestMlockRanges(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	buf := uint64(r.call(p, 9, 0, 4*4096, 3, 0x22, ^uint64(0), 0))
	for _, c := range []struct {
		nr, va, n, flags uint64
		want             int64
		locked           uint64
		why              string
	}{
		{nrMlock, buf + 100, 10, 0, 0, 4096, "an unaligned start is rounded down"},
		{nrMlock, buf, 4096, 0, 0, 4096, "locking a locked page again counts it once"},
		{nrMlock, buf, 8 * 4096, 0, -int64(syscall.ENOMEM), 4096, "a range with a hole"},
		{nrMlock, buf, ^uint64(0) - 10, 0, -int64(syscall.EINVAL), 4096, "a length that wraps"},
		{nrMlock2, buf, 2 * 4096, 2, -int64(syscall.EINVAL), 4096, "an unknown mlock2 flag"},
		{nrMlock2, buf, 2 * 4096, 1, 0, 2 * 4096, "MLOCK_ONFAULT"},
		{nrMunlock, buf, 4096, 0, 0, 4096, "munlock of one page"},
		{nrMunlock, buf, 4 * 4096, 0, 0, 0, "munlock of the rest"},
	} {
		if e := r.call(p, c.nr, c.va, c.n, c.flags); e != c.want {
			t.Errorf("%s: call %d = %d, want %d", c.why, c.nr, e, c.want)
		}
		if got := p.Mem().LockedBytes(); got != c.locked {
			t.Errorf("%s: %d bytes locked, want %d", c.why, got, c.locked)
		}
	}
	if !p.Mem().Mapped(buf, 4*4096) {
		t.Errorf("munlock unmapped the pages")
	}
}

func TestMlockallAndFork(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 9, 0, 2*4096, 3, 0x22, ^uint64(0), 0)
	if e := r.call(p, nrMlockall, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("mlockall(0) = %d, want EINVAL", e)
	}
	if e := r.call(p, nrMlockall, 1); e != 0 || p.Mem().LockedBytes() == 0 {
		t.Errorf("mlockall(MCL_CURRENT) = %d, %d bytes locked", e, p.Mem().LockedBytes())
	}
	kid := r.call(p, 57)
	if kid <= 0 {
		t.Fatalf("fork = %d", kid)
	}
	if got := proc.ProcessOf(r.sys, int(kid)).Mem().LockedBytes(); got != 0 {
		t.Errorf("fork's child has %d bytes locked; locks are not inherited", got)
	}
	if e := r.call(p, nrMunlockall); e != 0 || p.Mem().LockedBytes() != 0 {
		t.Errorf("munlockall = %d, %d bytes still locked", e, p.Mem().LockedBytes())
	}
}

// RLIMIT_MEMLOCK binds a process without CAP_IPC_LOCK: past it is ENOMEM,
// and a limit of 0 is EPERM.
func TestMlockLimit(t *testing.T) {
	r := newRig(t)
	p := r.user(1000) // no CAP_IPC_LOCK
	buf := uint64(r.call(p, 9, 0, 4*4096, 3, 0x22, ^uint64(0), 0))
	lim := make([]byte, 16)
	if e := r.call(p, 97, 8, scratch+1024); e != 0 || p.Mem().CopyIn(scratch+1024, lim) != nil ||
		le.Uint64(lim) != 8<<20 || le.Uint64(lim[8:]) != 8<<20 {
		t.Errorf("getrlimit(RLIMIT_MEMLOCK) = %d %x, want Linux's 8 MiB both", e, lim)
	}
	setMemlock(t, r, p, 2*4096)
	if e := r.call(p, nrMlock, buf, 2*4096); e != 0 {
		t.Errorf("mlock within RLIMIT_MEMLOCK = %d, want 0", e)
	}
	if e := r.call(p, nrMlock, buf+2*4096, 4096); e != -int64(syscall.ENOMEM) {
		t.Errorf("mlock past RLIMIT_MEMLOCK = %d, want ENOMEM", e)
	}
	r.call(p, nrMunlockall)
	setMemlock(t, r, p, 0)
	if e := r.call(p, nrMlock, buf, 4096); e != -int64(syscall.EPERM) {
		t.Errorf("mlock with RLIMIT_MEMLOCK 0 = %d, want EPERM", e)
	}
}

// setMemlock is setrlimit(RLIMIT_MEMLOCK, {n, n}).
func setMemlock(t *testing.T, r *rig, p *proc.Process, n uint64) {
	t.Helper()
	lim := make([]byte, 16)
	le.PutUint64(lim, n)
	le.PutUint64(lim[8:], n)
	r.put(p, scratch+1024, lim)
	if e := r.call(p, 160, 8, scratch+1024); e != 0 {
		t.Fatalf("setrlimit(RLIMIT_MEMLOCK, %d) = %d", n, e)
	}
}
