package proc

// limits.go - prlimit64, getrlimit and setrlimit (W12-S02; madvise is
// madvise.go's since W44-S03): what
// the Go runtime and libc ask at start-up. RLIMIT_NOFILE and RLIMIT_STACK
// are bounded by the kernel (since W41-S05 fs.nr_open for descriptors,
// Linux's 1024 and 4096 by default; the 8 MiB stack): above that their
// hard limits cannot be raised, by root either. Since W29-S03 every limit
// is kept per process as it is set, and inherited by fork (CPython's
// test_resource sets RLIMIT_FSIZE and reads it back): soft above hard is
// EINVAL, raising a hard limit needs root. NOFILE and STACK are enforced,
// and since W31-S03 FSIZE on writes to regular files (fsize.go, BUG-0091);
// since W44-S05 CORE starts at Linux's 0 soft and bounds a core dump
// (coredump.go); since W46-S02 NPROC starts at Linux's threads-max / 2
// (bash's builtins11 raises it and must be refused); since W46-S04 AS
// bounds new mappings (aslimit.go); the others are kept and
// reported, never applied. prlimit on
// another process needs root or the same real and effective user; a pid
// that is not there (or a negative one) is ESRCH. Never sleeps. Docs:
// docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	rlimInfinity = ^uint64(0)
	rlimitStack  = 3
	rlimitNofile = 7
	rlimitNproc  = 6
	// threadsMax is the nucleus's THREADS_MAX (nucleus/sched.h): Linux starts
	// RLIMIT_NPROC at half its threads-max, and so does Burrow (W46-S02).
	threadsMax   = 4096
	rlimitNlimit = 16
)

// limit is the kernel's (soft, hard) pair of resource r.
func limit(r uint64) (uint64, uint64) {
	switch r {
	case rlimitNofile:
		return defaultNofile, defaultNofileHard
	case rlimitStack:
		return StackSize, StackSize
	case rlimitNproc:
		return threadsMax / 2, threadsMax / 2
	case rlimitCore: // W44-S05: no core unless asked for, as Linux's default
		return 0, rlimInfinity
	case rlimitMemlock: // W53-S01: Linux's default since 5.16 (mlock.go)
		return defaultMemlockBytes, defaultMemlockBytes
	}
	return rlimInfinity, rlimInfinity
}

// limits is p's (soft, hard) pair of r: what it set, else the kernel's (p.mu).
func (p *Process) limits(r uint64) (uint64, uint64) {
	if l, set := p.rlims[r]; set {
		return l[0], l[1]
	}
	return limit(r)
}

// limitTarget is the process prlimit's pid names for p, or an errno.
func (p *Process) limitTarget(pid uint64) (*Process, int64) {
	n := int(int32(pid))
	if n == 0 {
		return p, 0
	}
	if n < 0 {
		return nil, -int64(syscall.ESRCH)
	}
	if n = p.in(n); n == 0 { // W39-S03: the caller's number
		return nil, -int64(syscall.ESRCH)
	}
	if n == p.PID { // BUG-0318: asked after the translation, not before
		return p, 0
	}
	p.sys.mu.Lock()
	q := p.sys.byPID[n]
	p.sys.mu.Unlock()
	if q == nil || q.zombie {
		return nil, -int64(syscall.ESRCH)
	}
	me, them := p.Cred(), q.Cred()
	if !me.capable(capSysResource) && (me.UID[idReal] != them.UID[idReal] || me.UID[idReal] != them.UID[idEff]) {
		return nil, -int64(syscall.EPERM)
	}
	return q, 0
}

// prlimit64(pid, resource, new, old).
func sysPrlimit64Fn(p *Process, a [6]uint64) (int64, bool) {
	q, e := p.limitTarget(a[0])
	if e < 0 {
		return ok(e)
	}
	return ok(q.rlimit(p, a[1], a[2], a[3]))
}

// rlimit reads old and sets new (either may be 0) of p's resource r for
// the caller by, whose memory holds both.
func (p *Process) rlimit(by *Process, r, newVA, oldVA uint64) int64 {
	if r >= rlimitNlimit {
		return -int64(syscall.EINVAL)
	}
	le := binary.LittleEndian
	var nb [16]byte
	if newVA != 0 {
		if err := by.mem.CopyIn(newVA, nb[:]); err != nil {
			return errno(err)
		}
	}
	p.mu.Lock()
	soft, hard := p.limits(r)
	p.mu.Unlock()
	if oldVA != 0 {
		var ob [16]byte
		le.PutUint64(ob[:], soft)
		le.PutUint64(ob[8:], hard)
		if err := by.mem.CopyOut(oldVA, ob[:]); err != nil {
			return errno(err)
		}
	}
	if newVA == 0 {
		return 0
	}
	ns, nh := le.Uint64(nb[:]), le.Uint64(nb[8:])
	fixed := rlimInfinity
	switch r {
	case rlimitNofile:
		fixed = nrOpen
	case rlimitStack:
		fixed = StackSize
	}
	cred := by.Cred()
	switch {
	case ns > nh:
		return -int64(syscall.EINVAL)
	case nh > fixed, nh > hard && !cred.capable(capSysResource):
		return -int64(syscall.EPERM) // NOFILE and STACK cannot grow; a lowered hard limit stays down
	}
	p.mu.Lock()
	if p.rlims == nil {
		p.rlims = map[uint64][2]uint64{}
	}
	p.rlims[r] = [2]uint64{ns, nh}
	p.mu.Unlock()
	if r == rlimitNofile { // the table hands out descriptors below the soft limit
		p.fds.max.Store(int32(ns))
	}
	// W46-S04: checked by every new mapping (aslimit.go). A vfork child still
	// runs in its parent's memory; its limit starts with its execve (BUG-0318)
	if r == rlimitAS && !(p.vforkDone != nil && p.mem.Shared()) {
		p.mem.setASLimit(ns)
	}
	return 0
}

func init() {
	table[28] = sysMadviseFn
	table[302] = sysPrlimit64Fn
	table[97] = func(p *Process, a [6]uint64) (int64, bool) { return ok(p.rlimit(p, a[0], 0, a[1])) }  // getrlimit
	table[160] = func(p *Process, a [6]uint64) (int64, bool) { return ok(p.rlimit(p, a[0], a[1], 0)) } // setrlimit
}
