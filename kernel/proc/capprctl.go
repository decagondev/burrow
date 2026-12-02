package proc

// capprctl.go - prctl's capability options (W38-S01): PR_SET_KEEPCAPS and
// its getter, PR_CAPBSET_READ and DROP, PR_SET_SECUREBITS and its getter,
// PR_SET_NO_NEW_PRIVS and its getter, PR_CAP_AMBIENT. Each argument check
// and error is Linux's (kernel/sys.c, security/commoncap.c cap_task_prctl).
// The credentials are the process's (cred.go), so a change is seen by all
// its threads; musl's programs expect no less. Never changes anything but
// the caller's own Cred. Docs: docs/04-plan/waves/WAVE-38-sandboxing.md.

import "syscall"

const (
	prGetKeepcaps     = 7
	prSetKeepcaps     = 8
	prCapbsetRead     = 23
	prCapbsetDrop     = 24
	prGetSecurebits   = 27
	prSetSecurebits   = 28
	prSetNoNewPrivs   = 38
	prGetNoNewPrivs   = 39
	prCapAmbient      = 47
	ambientIsSet      = 1
	ambientRaise      = 2
	ambientLower      = 3
	ambientClearAll   = 4
	secKeepCapsLocked = secKeepCaps << 1
)

// capPrctl answers the capability options; handled is false for any other.
func (p *Process) capPrctl(a [6]uint64) (res int64, handled bool) {
	switch a[0] {
	case prGetKeepcaps, prSetKeepcaps, prCapbsetRead, prCapbsetDrop,
		prGetSecurebits, prSetSecurebits, prSetNoNewPrivs, prGetNoNewPrivs, prCapAmbient:
	default:
		return 0, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.cred.clone()
	res = n.prctl(a)
	if res >= 0 {
		p.cred = n
	}
	return res, true
}

// prctl is one capability option applied to c: the call's result.
func (c *Cred) prctl(a [6]uint64) int64 {
	k := &c.Caps
	valid := a[1] <= capLast
	bit := uint64(1) << (a[1] & 63)
	switch a[0] {
	case prGetKeepcaps:
		return b2i(c.Secure&secKeepCaps != 0)
	case prSetKeepcaps:
		switch {
		case a[1] > 1:
			return -int64(syscall.EINVAL)
		case c.Secure&secKeepCapsLocked != 0:
			return -int64(syscall.EPERM)
		}
		c.Secure = c.Secure&^secKeepCaps | uint32(a[1])*secKeepCaps
	case prCapbsetRead:
		if !valid {
			return -int64(syscall.EINVAL)
		}
		return b2i(k.bnd()&bit != 0)
	case prCapbsetDrop:
		switch {
		case !c.nsCapable(c.User, capSetpcap): // W41-S08: in its user namespace
			return -int64(syscall.EPERM)
		case !valid:
			return -int64(syscall.EINVAL)
		}
		k.setBnd(k.bnd() &^ bit)
	case prGetSecurebits:
		return int64(c.Secure)
	case prSetSecurebits:
		old, want := uint64(c.Secure), a[1]
		switch {
		case (old&secAllLocks)>>1&(old^want) != 0, // a locked bit changed
			old&secAllLocks&^want != 0, // a lock taken away
			want&^(secAllLocks|secAllBits) != 0,
			!c.nsCapable(c.User, capSetpcap):
			return -int64(syscall.EPERM)
		}
		c.Secure = uint32(want)
	case prSetNoNewPrivs:
		if a[1] != 1 || a[2]|a[3]|a[4] != 0 {
			return -int64(syscall.EINVAL)
		}
		c.NoNewPrivs = true
	case prGetNoNewPrivs:
		if a[1]|a[2]|a[3]|a[4] != 0 {
			return -int64(syscall.EINVAL)
		}
		return b2i(c.NoNewPrivs)
	case prCapAmbient:
		return c.ambient(a[1], a[2], a[3]|a[4])
	}
	return 0
}

// ambient is PR_CAP_AMBIENT(op, cap, rest of the arguments).
func (c *Cred) ambient(op, cp, rest uint64) int64 {
	k := &c.Caps
	if op == ambientClearAll {
		if cp|rest != 0 {
			return -int64(syscall.EINVAL)
		}
		k.amb = 0
		return 0
	}
	if cp > capLast || rest != 0 {
		return -int64(syscall.EINVAL)
	}
	bit := uint64(1) << cp
	switch op {
	case ambientIsSet:
		return b2i(k.amb&bit != 0)
	case ambientRaise:
		if k.perm()&bit == 0 || k.inh&bit == 0 || c.Secure&secNoCapAmbientRaise != 0 {
			return -int64(syscall.EPERM)
		}
		k.amb |= bit
	case ambientLower:
		k.amb &^= bit
	default:
		return -int64(syscall.EINVAL)
	}
	return 0
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
