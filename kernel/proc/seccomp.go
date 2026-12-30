package proc

// seccomp.go - seccomp(2) and prctl's PR_SET_SECCOMP (W38-S02): a thread's
// mode (none, strict, filter) and its chain of filters (kernel/seccomp),
// copied to the threads it creates and kept by execve; installing a filter
// needs no_new_privs or CAP_SYS_ADMIN; TSYNC puts the caller's chain on
// every thread whose own is below it. Thread.syscall asks check before
// every call, on both of the dispatcher's paths (quick.go declines a call
// the chain does not allow outright), before W37's deny rules. Never runs
// a call its chain refused. Docs: WAVE-38-sandboxing.md (S02).

import (
	"encoding/binary"
	"syscall"

	"burrow/kernel/seccomp"
)

const (
	sysSeccomp        = 317
	secOpStrict       = 0 // SECCOMP_SET_MODE_STRICT
	secOpFilter       = 1 // SECCOMP_SET_MODE_FILTER
	secOpActionAvail  = 2 // SECCOMP_GET_ACTION_AVAIL
	secOpNotifSizes   = 3 // SECCOMP_GET_NOTIF_SIZES
	secFlagTsync      = 1
	secFlagLog        = 2
	secFlagSpecAllow  = 4
	secFlagTsyncEsrch = 16
	secModeStrict     = 1
	secModeFilter     = 2
	prGetSeccomp      = 21
	prSetSeccomp      = 22
	fprogBytes        = 16 // struct sock_fprog: len, padding, filter
)

// secState is a thread's mode and chain, replaced whole (never changed in
// place) so the dispatcher reads it with one load.
type secState struct {
	mode   int
	filter *seccomp.Filter
}

func (t *Thread) secLoad() *secState { return t.sec.Load() }

// sysSeccompFn is seccomp(op, flags, args).
func sysSeccompFn(t *Thread, a [6]uint64) (int64, bool) {
	switch a[0] {
	case secOpStrict:
		if a[1] != 0 || a[2] != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		return ok(t.setStrict())
	case secOpFilter:
		return ok(t.setFilter(a[1], a[2]))
	case secOpActionAvail:
		if a[1] != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		var b [4]byte
		if err := t.p.mem.CopyIn(a[2], b[:]); err != nil {
			return ok(errno(err))
		}
		if !seccomp.Known(binary.LittleEndian.Uint32(b[:])) {
			return ok(-int64(syscall.EOPNOTSUPP))
		}
		return ok(0)
	case secOpNotifSizes: // struct seccomp_notif_sizes, for libseccomp's probe
		if a[1] != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		var b [6]byte
		binary.LittleEndian.PutUint16(b[0:], 80) // struct seccomp_notif
		binary.LittleEndian.PutUint16(b[2:], 24) // struct seccomp_notif_resp
		binary.LittleEndian.PutUint16(b[4:], seccomp.DataBytes)
		return ok(errno(t.p.mem.CopyOut(a[2], b[:])))
	}
	return ok(-int64(syscall.EINVAL))
}

// setStrict is SECCOMP_SET_MODE_STRICT: only read, write, exit and
// rt_sigreturn from now on.
func (t *Thread) setStrict() int64 {
	defer t.filterChanged() // W55-S03, after the lock (quickfutex.go)
	p := t.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := t.secLoad(); st != nil && st.mode != 0 {
		return -int64(syscall.EINVAL)
	}
	t.sec.Store(&secState{mode: secModeStrict})
	return 0
}

// setFilter is SECCOMP_SET_MODE_FILTER with flags and the sock_fprog at va.
func (t *Thread) setFilter(flags, va uint64) (res int64) {
	defer t.filterChanged() // W55-S03, after the lock (quickfutex.go)
	p := t.p
	defer func() {
		if res > 0 { // TSYNC's thread that cannot follow, as the caller numbers it (BUG-0329)
			res = int64(p.out(int(res)))
		}
	}()
	if flags&^(secFlagTsync|secFlagLog|secFlagSpecAllow|secFlagTsyncEsrch) != 0 {
		return -int64(syscall.EINVAL) // NEW_LISTENER: no user notification on Burrow
	}
	var hdr [fprogBytes]byte
	if err := p.mem.CopyIn(va, hdr[:]); err != nil {
		return errno(err)
	}
	n := int(binary.LittleEndian.Uint16(hdr[:]))
	if n == 0 || n > seccomp.MaxInsns {
		return -int64(syscall.EINVAL)
	}
	code := make([]byte, n*seccomp.InsnBytes)
	if err := p.mem.CopyIn(binary.LittleEndian.Uint64(hdr[8:]), code); err != nil {
		return errno(err)
	}
	prog := seccomp.Decode(code)
	if seccomp.Check(prog) != nil {
		return -int64(syscall.EINVAL)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := &p.cred; !c.NoNewPrivs && !c.nsCapable(c.User, capSysAdmin) { // W41-S08: in its user namespace, as Linux
		return -int64(syscall.EACCES)
	}
	old := t.secLoad()
	var below *seccomp.Filter
	if old != nil {
		if old.mode == secModeStrict {
			return -int64(syscall.EINVAL)
		}
		below = old.filter
	}
	f, err := seccomp.Push(below, prog, flags&secFlagLog != 0)
	if err != nil {
		return -int64(syscall.ENOMEM)
	}
	st := &secState{mode: secModeFilter, filter: f}
	if flags&secFlagTsync != 0 {
		for _, o := range p.threads {
			if o == t || o.exited {
				continue
			}
			if ost := o.secLoad(); ost != nil && (ost.mode == secModeStrict || !f.Descends(ost.filter)) {
				if flags&secFlagTsyncEsrch != 0 {
					return -int64(syscall.ESRCH)
				}
				return int64(o.TID) // the thread that cannot follow
			}
		}
		for _, o := range p.threads {
			if !o.exited {
				o.sec.Store(st)
			}
		}
	}
	t.sec.Store(st)
	return 0
}

// inheritSec gives c the seccomp state of t, which created it.
func (c *Thread) inheritSec(t *Thread) {
	if st := t.secLoad(); st != nil {
		c.sec.Store(st)
	}
}

// secPrctl answers PR_GET_SECCOMP and PR_SET_SECCOMP; handled is false
// for any other option.
func (t *Thread) secPrctl(a [6]uint64) (int64, bool) {
	switch a[0] {
	case prGetSeccomp:
		if st := t.secLoad(); st != nil {
			return int64(st.mode), true
		}
		return 0, true
	case prSetSeccomp:
		switch a[1] {
		case secModeStrict:
			if a[2] != 0 {
				return -int64(syscall.EINVAL), true
			}
			return t.setStrict(), true
		case secModeFilter:
			return t.setFilter(0, a[2]), true
		}
		return -int64(syscall.EINVAL), true
	}
	return 0, false
}

// secFilters is t's mode and how many filters it holds (/proc's status).
func (t *Thread) secFilters() (mode, filters int) {
	if st := t.secLoad(); st != nil {
		return st.mode, st.filter.Count()
	}
	return 0, 0
}

func init() { ttable[sysSeccomp] = sysSeccompFn }
